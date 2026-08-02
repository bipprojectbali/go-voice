package vad

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	ort "github.com/yalue/onnxruntime_go"
)

// TestMain menginisialisasi ONNX Runtime environment HANYA bila
// GOVOICE_ONNXRUNTIME_LIB di-set — supaya `go test ./...` default (tanpa
// env var itu) tetap offline & cepat (tidak butuh libonnxruntime.dylib sama
// sekali), sesuai prinsip test tts-go (unit test murni jalan tanpa
// runtime). Test yg butuh model asli (TestDetectorMatchesPython dkk) di-skip
// terpisah via GOVOICE_SILERO_VAD_ONNX bila model tidak ada — env var lib
// dan env var model sengaja independen, krn keduanya prasyarat berbeda.
func TestMain(m *testing.M) {
	lib := os.Getenv("GOVOICE_ONNXRUNTIME_LIB")
	if lib == "" {
		os.Exit(m.Run())
	}
	ort.SetSharedLibraryPath(lib)
	if err := ort.InitializeEnvironment(); err != nil {
		panic("InitializeEnvironment: " + err.Error())
	}
	code := m.Run()
	ort.DestroyEnvironment()
	os.Exit(code)
}

// sileroFixture: hasil forward-pass Python (onnxruntime langsung thd
// silero_vad.onnx, DENGAN context buffer 64-sample WAJIB v5 -- lihat
// contextSize di silero.go -- state RNN & context dibawa antar-chunk
// berurutan) -- ground truth utk verifikasi Detector.Process Go menghasilkan
// probabilitas yg SAMA. Butuh model asli (env-gated via -short atau
// ketiadaan file model), lihat TestDetectorMatchesPython.
//
// Sumber audio: 8 chunk pertama cmd/aec-smoke/sample-tts.wav (ucapan TTS
// asli, resample 44100->16000 linear) -- BUKAN noise acak sintetis spt
// fixture versi lama (np.random.seed(42), yg kebetulan tetap "exact-match"
// meski dibuat TANPA context buffer krn bug yg sama ada di kedua sisi --
// pelajaran: fixture speech-detection harus pakai audio ucapan sungguhan,
// bukan cuma noise, supaya regresi context buffer ketahuan).
type sileroFixture struct {
	Chunks       [][]float32 `json:"chunks"`
	Probs        []float32   `json:"probs"`
	SampleRateHz int         `json:"sample_rate"`
}

// TestDetectorMatchesPython memverifikasi Detector.Process (dgn state RNN
// dibawa antar-chunk berurutan, TIDAK di-Reset di antaranya) menghasilkan
// probabilitas yg SAMA dgn onnxruntime Python pada urutan chunk yg SAMA.
// Ini WAJIB krn state RNN yg salah dibawa (atau ke-reset tanpa sengaja)
// akan membuat deteksi VAD salah tanpa error yg jelas (model tetap "jalan",
// cuma prob-nya keliru).
func TestDetectorMatchesPython(t *testing.T) {
	b, err := os.ReadFile("testdata/silero_vad_fixture.json")
	if err != nil {
		t.Skipf("testdata/silero_vad_fixture.json tidak ada (%v)", err)
	}
	var fx sileroFixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}

	modelPath := os.Getenv("GOVOICE_SILERO_VAD_ONNX")
	if modelPath == "" {
		t.Skip("GOVOICE_SILERO_VAD_ONNX tidak diset — test ini butuh model .onnx asli (env-gated, lihat plan test strategy)")
	}

	det, err := New(modelPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer det.Destroy()

	var lastProb float32
	for i, chunk := range fx.Chunks {
		prob, err := det.Process(chunk)
		if err != nil {
			t.Fatalf("Process chunk %d: %v", i, err)
		}
		want := fx.Probs[i]
		diff := math.Abs(float64(prob - want))
		if diff > 1e-4 {
			t.Errorf("chunk %d: prob=%.6f, want %.6f (diff=%.6f)", i, prob, want, diff)
		}
		lastProb = prob
	}

	// Regression guard utk bug context-buffer (lihat contextSize di
	// silero.go): fixture ini sengaja berisi ucapan TTS sungguhan yg makin
	// jelas terdengar di chunk terakhir -- kalau context buffer hilang lagi
	// di masa depan, prob akan macet di ~0.001 utk SEMUA chunk (persis bug
	// nyata yg pernah terjadi, ditemukan lewat uji coba mic+speaker
	// sungguhan) dan assertion exact-match di atas SAJA tidak akan
	// menangkapnya kalau fixture ikut diregenerasi dgn bug yg sama. Assertion
	// eksplisit ini independen dari fixture: pastikan model BISA memberi
	// prob tinggi sama sekali pada ucapan jelas.
	const wantHighProb = 0.5
	if lastProb < wantHighProb {
		t.Errorf("chunk terakhir (ucapan TTS jelas) prob=%.4f, want >= %.2f -- kemungkinan context buffer (contextSize di silero.go) hilang/salah", lastProb, wantHighProb)
	}
}

func TestDetector_rejectsWrongChunkSize(t *testing.T) {
	modelPath := os.Getenv("GOVOICE_SILERO_VAD_ONNX")
	if modelPath == "" {
		t.Skip("GOVOICE_SILERO_VAD_ONNX tidak diset")
	}
	det, err := New(modelPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer det.Destroy()

	_, err = det.Process(make([]float32, 100))
	if err == nil {
		t.Fatal("chunk salah ukuran seharusnya error, bukan panic/diam")
	}
}

func TestDetector_loadMissingFile(t *testing.T) {
	if _, err := New("testdata/nonexistent.onnx"); err == nil {
		t.Fatal("file model hilang seharusnya error, bukan panic")
	}
}
