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

// Detector membungkus satu sesi ONNX Silero VAD + state RNN yg dibawa
// antar-chunk. TIDAK goroutine-safe (state internal dimutasi tiap
// panggilan Process) — sama semantik dgn aec.AEC.
type Detector struct {
	sess  *ort.DynamicAdvancedSession
	state []float32 // [2,1,128] flat, dibawa antar-chunk
}

// New memuat silero_vad.onnx dari path.
func New(path string) (*Detector, error) {
	sess, err := ort.NewDynamicAdvancedSession(path,
		[]string{"input", "state", "sr"},
		[]string{"output", "stateN"}, nil)
	if err != nil {
		return nil, fmt.Errorf("load silero_vad.onnx: %w", err)
	}
	return &Detector{sess: sess, state: make([]float32, stateLen)}, nil
}

// Destroy melepas sesi ONNX.
func (d *Detector) Destroy() {
	d.sess.Destroy()
}

// Reset mengembalikan state RNN ke nol — panggil di awal sesi/giliran baru
// supaya state dari giliran sebelumnya tidak bocor (analog aec.AEC.Reset()).
func (d *Detector) Reset() {
	for i := range d.state {
		d.state[i] = 0
	}
}

// Process menghitung probabilitas ucapan manusia utk satu chunk (WAJIB
// persis ChunkSize=512 sample, float32 [-1,1], 16kHz). Mengembalikan
// probabilitas [0,1] — makin tinggi makin mirip ucapan manusia.
func (d *Detector) Process(chunk []float32) (prob float32, err error) {
	if len(chunk) != ChunkSize {
		return 0, fmt.Errorf("vad: chunk harus persis %d sample, dapat %d", ChunkSize, len(chunk))
	}

	inputTensor, err := ort.NewTensor(ort.NewShape(1, int64(ChunkSize)), append([]float32(nil), chunk...))
	if err != nil {
		return 0, err
	}
	defer inputTensor.Destroy()

	stateTensor, err := ort.NewTensor(ort.NewShape(stateDim0, stateDim1, stateDim2), append([]float32(nil), d.state...))
	if err != nil {
		return 0, err
	}
	defer stateTensor.Destroy()

	// sr sbg tensor shape [1] (bukan scalar murni "()") — onnxruntime_go
	// menolak shape kosong (Shape.Validate: ZeroShapeLengthError), dan
	// diverifikasi langsung bhw model menerima shape [1] dgn baik (sama
	// hasilnya dgn scalar di Python onnxruntime).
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
	return probT.GetData()[0], nil
}
