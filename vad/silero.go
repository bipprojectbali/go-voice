// Package vad: deteksi aktivitas suara (Silero VAD) + barge-in detector
// pasca-AEC. Model Silero VAD (MIT license, snakers4/silero-vad) BEDA dari
// model FSMN yg ada di ~/.wibu/vad/ (arsitektur berbeda, tidak kompatibel).
package vad

import (
	"fmt"

	ort "github.com/yalue/onnxruntime_go"
)

// SampleRate: Silero VAD di sini dipakai di 16kHz (sama dgn aec.SampleRate,
// stt.SampleRate) — model juga mendukung 8kHz tapi go-voice konsisten 16kHz
// di semua komponen.
const SampleRate = 16000

// ChunkSize: ukuran chunk WAJIB (sample) utk SampleRate=16000 — dikonfirmasi
// via uji langsung thd model (256/512 diterima utk konfigurasi lain, 512
// khusus utk 16kHz sesuai arsitektur decoder RNN internal model; 1024/1536
// GAGAL dgn error shape LSTM). Jangan ubah tanpa verifikasi ulang model.
const ChunkSize = 512

// stateShape: [2,1,128] — 2 layer LSTM x batch=1 x hidden=128, dikonfirmasi
// dari graph model (onnx.load) + uji forward-pass nyata.
const stateDim0, stateDim1, stateDim2 = 2, 1, 128
const stateLen = stateDim0 * stateDim1 * stateDim2

// contextSize: jumlah sample "context" dari EKOR chunk sebelumnya yg WAJIB
// digabung DI DEPAN tiap chunk baru sebelum dikirim ke model -- arsitektur
// Silero VAD v5 (BEDA dari v4 yg tidak butuh ini). Tanpa ini model
// memberi prob nyaris nol utk SEMUA audio (bug nyata yg pernah terjadi --
// diverifikasi lewat isolasi total: prob naik dari 0.001 ke 0.99 pada
// rekaman yg SAMA persis setelah context ditambahkan). Nilai 64 dikonfirmasi
// dari kode resmi (OnnxWrapper.__call__ di
// github.com/snakers4/silero-vad/blob/master/src/silero_vad/utils_vad.py):
// context_size = 64 untuk sr=16000 (32 untuk sr=8000, TIDAK dipakai project
// ini krn SampleRate selalu 16000).
const contextSize = 64

// Detector membungkus satu sesi ONNX Silero VAD + state RNN + context
// buffer, keduanya dibawa antar-chunk. TIDAK goroutine-safe (state internal
// dimutasi tiap panggilan Process) -- sama semantik dgn aec.AEC.
type Detector struct {
	sess    *ort.DynamicAdvancedSession
	state   []float32 // [2,1,128] flat, dibawa antar-chunk
	context []float32 // [contextSize] flat, ekor input gabungan panggilan sebelumnya
}

// New memuat silero_vad.onnx dari path.
func New(path string) (*Detector, error) {
	// IntraOpNumThreads=1: model kecil (~2MB), dipanggil tiap 32ms (ChunkSize)
	// atau lebih sering (BargeInDetector, dua instance mic+far) -- TANPA ini
	// tiap Detector membuat thread pool seukuran seluruh core CPU fisik,
	// menyebabkan thread oversubscription parah saat banyak session ONNX
	// aktif bersamaan (project ini total 11 session: aec/dtlnaec.go
	// punya komentar lebih lengkap soal riset & gejala nyata yg ditemukan).
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, fmt.Errorf("NewSessionOptions: %w", err)
	}
	defer opts.Destroy()
	if err := opts.SetIntraOpNumThreads(1); err != nil {
		return nil, fmt.Errorf("SetIntraOpNumThreads: %w", err)
	}
	// allow_spinning=0: TANPA ini thread pool busy-loop menyita CPU signifikan
	// bahkan saat idle (bug nyata: proses go-voice >200% CPU diam, laptop
	// panas) -- lihat komentar lebih lengkap di aec/dtlnaec.go.
	if err := opts.AddSessionConfigEntry("session.intra_op.allow_spinning", "0"); err != nil {
		return nil, fmt.Errorf("AddSessionConfigEntry allow_spinning: %w", err)
	}

	sess, err := ort.NewDynamicAdvancedSession(path,
		[]string{"input", "state", "sr"},
		[]string{"output", "stateN"}, opts)
	if err != nil {
		return nil, fmt.Errorf("load silero_vad.onnx: %w", err)
	}
	return &Detector{sess: sess, state: make([]float32, stateLen), context: make([]float32, contextSize)}, nil
}

// Destroy melepas sesi ONNX.
func (d *Detector) Destroy() {
	d.sess.Destroy()
}

// Reset mengembalikan state RNN & context buffer ke nol -- panggil di awal
// sesi/giliran baru supaya state dari giliran sebelumnya tidak bocor
// (analog aec.AEC.Reset()). Context HARUS ikut di-reset (sama seperti
// reset_states() resmi Python men-nolkan self._context juga), krn context
// basi dari giliran lama akan mencemari 64 sample pertama giliran baru.
func (d *Detector) Reset() {
	for i := range d.state {
		d.state[i] = 0
	}
	for i := range d.context {
		d.context[i] = 0
	}
}

// Process menghitung probabilitas ucapan manusia utk satu chunk (WAJIB
// persis ChunkSize=512 sample, float32 [-1,1], 16kHz). Mengembalikan
// probabilitas [0,1] -- makin tinggi makin mirip ucapan manusia.
//
// Input yg dikirim ke model BUKAN chunk mentah, tapi context (64 sample
// ekor chunk sebelumnya) + chunk (512 sample) digabung jadi 576 sample --
// lihat komentar contextSize. context di-update dari 64 sample TERAKHIR
// input gabungan ini setelah tiap panggilan (port persis dari
// OnnxWrapper.__call__ resmi: `self._context = x[..., -context_size:]`).
func (d *Detector) Process(chunk []float32) (prob float32, err error) {
	if len(chunk) != ChunkSize {
		return 0, fmt.Errorf("vad: chunk harus persis %d sample, dapat %d", ChunkSize, len(chunk))
	}

	input := make([]float32, contextSize+ChunkSize)
	copy(input, d.context)
	copy(input[contextSize:], chunk)

	inputTensor, err := ort.NewTensor(ort.NewShape(1, int64(len(input))), input)
	if err != nil {
		return 0, err
	}
	defer inputTensor.Destroy()

	stateTensor, err := ort.NewTensor(ort.NewShape(stateDim0, stateDim1, stateDim2), append([]float32(nil), d.state...))
	if err != nil {
		return 0, err
	}
	defer stateTensor.Destroy()

	srTensor, err := ort.NewTensor(ort.NewShape(1), []int64{SampleRate})
	if err != nil {
		return 0, err
	}
	defer srTensor.Destroy()

	out := []ort.Value{nil, nil}
	if err := d.sess.Run([]ort.Value{inputTensor, stateTensor, srTensor}, out); err != nil {
		return 0, fmt.Errorf("run: %w", err)
	}
	probT := out[0].(*ort.Tensor[float32])
	stateT := out[1].(*ort.Tensor[float32])
	defer probT.Destroy()
	defer stateT.Destroy()

	copy(d.state, stateT.GetData())
	copy(d.context, input[len(input)-contextSize:])
	return probT.GetData()[0], nil
}
