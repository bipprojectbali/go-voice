// Package aec adalah port Go dari neural_aec.py (project wibu-agent, dibaca
// sbg referensi arsitektur, TIDAK disalin) — dua-stage DTLN-aec via ONNX
// (bukan TFLite asli), state LSTM dibawa antar-blok, overlap-add.
//
// Copy verbatim (hanya nama package diubah dari dtlnaec->aec) dari
// tts-go/spike/aec-poc/dtlnaec — sudah tervalidasi numerik (diff <1e-5 vs
// Python/TFLite asli, margin -42.23dB Go vs -41.9dB Python) dan live nyata
// (-31dB reduksi echo, mic+speaker sungguhan, termasuk double-talk). Lihat
// tts-go/spike/aec-poc/cmd/dtln-probe/README.md dan cmd/dtln-live/README.md
// untuk detail riset lengkap & cara regenerasi model .onnx.
package aec

import (
	"fmt"
	"math"

	ort "github.com/yalue/onnxruntime_go"
	"gonum.org/v1/gonum/dsp/fourier"
)

// SampleRate: DTLN-aec hanya dilatih untuk 16kHz (lihat neural_aec.py).
const SampleRate = 16000

const (
	blockLen   = 512
	blockShift = 128 // 8ms @16kHz — ukuran hop yg WAJIB dipakai pemanggil
)

// BlockShift adalah ukuran hop (sample) yg wajib dipakai tiap panggilan
// Process — sesuai training DTLN-aec (overlap-add 512/128).
const BlockShift = blockShift

// AEC memegang dua ONNX session + state LSTM + buffer overlap-add.
// Reusable lintas panggilan Process, TIDAK goroutine-safe (state internal
// dimutasi tiap panggilan — panggil dari satu goroutine/callback saja).
type AEC struct {
	sess1, sess2 *ort.DynamicAdvancedSession
	fft          *fourier.FFT

	state1, state2 []float32 // [1,2,256,2] flat, dibawa antar-blok

	bufMic, bufFar, bufOut []float64 // sliding buffer overlap-add, panjang blockLen
}

// New memuat dtln_aec_256_{1,2}.onnx dari onnxDir. Panggil setelah
// ort.InitializeEnvironment() (pemanggil bertanggung jawab atas lifecycle
// environment ONNX Runtime, sama seperti tts-go's runGenerate).
func New(onnxDir string) (*AEC, error) {
	// IntraOpNumThreads=1: TANPA ini, default ONNX Runtime membuat thread
	// pool SEUKURAN SELURUH CORE CPU FISIK per session (dikonfirmasi lewat
	// riset -- lihat onnxruntime.ai/docs/performance/tune-performance/
	// threading.html). Project ini punya 11 session ONNX aktif bersamaan
	// (AEC 2 + VAD 1 + BargeIn 2 + STT 2 + TTS 4), semuanya tanpa opsi ini
	// sebelumnya -- thread oversubscription parah, terbukti lewat gejala
	// nyata: hopWorker (talkmode/session.go) yg secara mikrobenchmark
	// terisolasi cuma ~1ms/hop, tapi di jalan nyata (STT+TTS aktif
	// bersamaan) hopEvents channel TERUS penuh, bukan cuma warm-up
	// transient. AEC dipanggil tiap 8ms (real-time) -- 1 thread cukup
	// (model kecil, ~1ms), dan MENGHINDARI monopoli core jauh lebih
	// penting drpd paralelisme internal.
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, fmt.Errorf("NewSessionOptions: %w", err)
	}
	defer opts.Destroy()
	if err := opts.SetIntraOpNumThreads(1); err != nil {
		return nil, fmt.Errorf("SetIntraOpNumThreads: %w", err)
	}
	// allow_spinning=0: default ONNX Runtime men-spin-wait thread pool
	// (busy-loop, BUKAN tidur/blocking) sebelum idle demi latensi wake-up
	// lebih rendah -- TAPI itu artinya CPU tetap tersita signifikan bahkan
	// saat TIDAK ada inferensi berjalan sama sekali. Dgn 11 session ONNX
	// project ini, totalnya jadi >200% CPU idle (bug nyata yg ditemukan lgs
	// lewat uji coba: proses go-voice makan 2+ core penuh bahkan diam,
	// laptop panas). Kasus identik pernah dilaporkan resmi -- lihat
	// github.com/commaai/openpilot/issues/22736 ("100% CPU on onnxruntime
	// threads caused by spin-waits"). AEC dipanggil tiap 8ms real-time --
	// trade-off latensi wake-up sedikit lebih tinggi (microsecond-level)
	// utk CPU idle jauh lebih rendah sangat sepadan di sini.
	if err := opts.AddSessionConfigEntry("session.intra_op.allow_spinning", "0"); err != nil {
		return nil, fmt.Errorf("AddSessionConfigEntry allow_spinning: %w", err)
	}

	sess1, err := ort.NewDynamicAdvancedSession(onnxDir+"/dtln_aec_256_1.onnx",
		[]string{"input_3", "input_5", "input_4"},
		[]string{"Identity", "Identity_1"}, opts)
	if err != nil {
		return nil, fmt.Errorf("load stage1: %w", err)
	}
	sess2, err := ort.NewDynamicAdvancedSession(onnxDir+"/dtln_aec_256_2.onnx",
		[]string{"input_6", "input_8", "input_7"},
		[]string{"Identity", "Identity_1"}, opts)
	if err != nil {
		sess1.Destroy()
		return nil, fmt.Errorf("load stage2: %w", err)
	}
	return &AEC{
		sess1:  sess1,
		sess2:  sess2,
		fft:    fourier.NewFFT(blockLen),
		state1: make([]float32, 2*256*2),
		state2: make([]float32, 2*256*2),
		bufMic: make([]float64, blockLen),
		bufFar: make([]float64, blockLen),
		bufOut: make([]float64, blockLen),
	}, nil
}

// Destroy melepas kedua ONNX session.
func (d *AEC) Destroy() {
	d.sess1.Destroy()
	d.sess2.Destroy()
}

// Reset mengembalikan state LSTM & buffer overlap-add ke nol — panggil di
// awal sesi/giliran baru (analog det.reset() di bargein.py) supaya state
// dari giliran sebelumnya tidak bocor ke giliran berikutnya.
func (d *AEC) Reset() {
	for i := range d.state1 {
		d.state1[i] = 0
	}
	for i := range d.state2 {
		d.state2[i] = 0
	}
	for i := range d.bufMic {
		d.bufMic[i] = 0
		d.bufFar[i] = 0
		d.bufOut[i] = 0
	}
}

// Process membersihkan satu hop (BlockShift=128 sample, WAJIB persis segitu)
// audio mic dari echo far-end. micHop & farHop harus float32 [-1,1], 16kHz.
// Mengembalikan error (bukan panic) krn Process bisa dipanggil dari audio
// callback real-time — panic di situ akan mematikan seluruh device stream
// tanpa jejak yang jelas.
func (d *AEC) Process(micHop, farHop []float32) ([]float32, error) {
	if len(micHop) != blockShift || len(farHop) != blockShift {
		return nil, fmt.Errorf("aec: hop harus persis %d sample, dapat mic=%d far=%d",
			blockShift, len(micHop), len(farHop))
	}

	shiftBuf(d.bufMic, micHop)
	shiftBuf(d.bufFar, farHop)

	// --- stage 1: masking domain frekuensi ---
	fftMic := d.fft.Coefficients(nil, d.bufMic) // len blockLen/2+1 = 257
	fftFar := d.fft.Coefficients(nil, d.bufFar)

	magMic := make([]float32, len(fftMic))
	magFar := make([]float32, len(fftFar))
	for i, c := range fftMic {
		magMic[i] = float32(cmplxAbs(c))
	}
	for i, c := range fftFar {
		magFar[i] = float32(cmplxAbs(c))
	}

	mask, newState1, err := d.runStage1(magMic, magFar)
	if err != nil {
		return nil, fmt.Errorf("stage1: %w", err)
	}
	copy(d.state1, newState1)

	// blok = irfft(fftMic * mask) — port dari neural_aec.py:
	// `blok = np.fft.irfft(fft_mic * mask)`
	masked := make([]complex128, len(fftMic))
	for i, c := range fftMic {
		masked[i] = c * complex(float64(mask[i]), 0)
	}
	blokF64 := d.fft.Sequence(nil, masked)
	for i := range blokF64 {
		blokF64[i] /= float64(blockLen) // gonum unnormalized, numpy ternormalisasi
	}
	blok := make([]float32, blockLen)
	for i, v := range blokF64 {
		blok[i] = float32(v)
	}

	// --- stage 2: penyaringan domain waktu ---
	bufFarF32 := make([]float32, blockLen)
	for i, v := range d.bufFar {
		bufFarF32[i] = float32(v)
	}
	outBlock, newState2, err := d.runStage2(blok, bufFarF32)
	if err != nil {
		return nil, fmt.Errorf("stage2: %w", err)
	}
	copy(d.state2, newState2)

	// overlap-add (port neural_aec.py: buf_out[:-shift]=buf_out[shift:];
	// buf_out[-shift:]=0; buf_out += out_block; keluar = buf_out[:shift])
	shiftBufZero(d.bufOut, blockShift)
	for i := 0; i < blockLen; i++ {
		d.bufOut[i] += float64(outBlock[i])
	}
	hopOut := make([]float32, blockShift)
	for i := 0; i < blockShift; i++ {
		hopOut[i] = float32(d.bufOut[i])
	}
	return hopOut, nil
}

func (d *AEC) runStage1(magMic, magFar []float32) (mask, newState []float32, err error) {
	tMic, err := ort.NewTensor(ort.NewShape(1, 1, int64(len(magMic))), magMic)
	if err != nil {
		return nil, nil, err
	}
	defer tMic.Destroy()
	tState, err := ort.NewTensor(ort.NewShape(1, 2, 256, 2), append([]float32(nil), d.state1...))
	if err != nil {
		return nil, nil, err
	}
	defer tState.Destroy()
	tFar, err := ort.NewTensor(ort.NewShape(1, 1, int64(len(magFar))), magFar)
	if err != nil {
		return nil, nil, err
	}
	defer tFar.Destroy()

	outs := []ort.Value{nil, nil}
	if err := d.sess1.Run([]ort.Value{tMic, tState, tFar}, outs); err != nil {
		return nil, nil, err
	}
	maskT := outs[0].(*ort.Tensor[float32])
	stateT := outs[1].(*ort.Tensor[float32])
	defer maskT.Destroy()
	defer stateT.Destroy()

	return append([]float32(nil), maskT.GetData()...), append([]float32(nil), stateT.GetData()...), nil
}

func (d *AEC) runStage2(block, bufFar []float32) (outBlock, newState []float32, err error) {
	tBlock, err := ort.NewTensor(ort.NewShape(1, 1, int64(len(block))), block)
	if err != nil {
		return nil, nil, err
	}
	defer tBlock.Destroy()
	tState, err := ort.NewTensor(ort.NewShape(1, 2, 256, 2), append([]float32(nil), d.state2...))
	if err != nil {
		return nil, nil, err
	}
	defer tState.Destroy()
	tFar, err := ort.NewTensor(ort.NewShape(1, 1, int64(len(bufFar))), bufFar)
	if err != nil {
		return nil, nil, err
	}
	defer tFar.Destroy()

	outs := []ort.Value{nil, nil}
	if err := d.sess2.Run([]ort.Value{tBlock, tState, tFar}, outs); err != nil {
		return nil, nil, err
	}
	outT := outs[0].(*ort.Tensor[float32])
	stateT := outs[1].(*ort.Tensor[float32])
	defer outT.Destroy()
	defer stateT.Destroy()

	return append([]float32(nil), outT.GetData()...), append([]float32(nil), stateT.GetData()...), nil
}

func shiftBuf(buf []float64, hop []float32) {
	n := len(hop)
	copy(buf, buf[n:])
	for i, v := range hop {
		buf[len(buf)-n+i] = float64(v)
	}
}

func shiftBufZero(buf []float64, n int) {
	copy(buf, buf[n:])
	for i := len(buf) - n; i < len(buf); i++ {
		buf[i] = 0
	}
}

func cmplxAbs(c complex128) float64 {
	return math.Hypot(real(c), imag(c))
}
