package stt

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

// melFixture: fixture dari Python (openai/whisper/audio.py formula asli,
// sinyal sintetis reproducible) — lihat komentar di TestLogMelSpectrogram.
type melFixture struct {
	Audio        []float32 `json:"audio"`
	NFFT         int       `json:"n_fft"`
	HopLength    int       `json:"hop_length"`
	MelShape     []int     `json:"mel_shape"`
	Mel          []float64 `json:"mel"`
	Audio30Len   int       `json:"audio30_len"`
	Mel30NFrames int       `json:"mel30_nframes"`
}

func TestLoadMelFilters(t *testing.T) {
	filters, err := LoadMelFilters("testdata/preprocessor_config.json")
	if err != nil {
		t.Fatalf("LoadMelFilters: %v", err)
	}
	if len(filters) != NMels {
		t.Fatalf("len(filters) = %d, want %d", len(filters), NMels)
	}
	if len(filters[0]) != NFFT/2+1 {
		t.Fatalf("len(filters[0]) = %d, want %d", len(filters[0]), NFFT/2+1)
	}
}

func TestLoadMelFilters_missingFile(t *testing.T) {
	if _, err := LoadMelFilters("testdata/nonexistent.json"); err == nil {
		t.Fatal("file hilang seharusnya error, bukan panic/diam")
	}
}

// TestLogMelSpectrogramMatchesPython memverifikasi LogMelSpectrogram Go
// menghasilkan angka yg SAMA (dalam toleransi) dgn implementasi Python
// (openai/whisper/audio.py formula asli, di-generate dari
// /tmp/whisper-poc/gen_mel_fixture.py — sinyal sintetis 1 detik 440Hz+noise,
// seed=42, reproducible). Ini gerbang validasi WAJIB sebelum decode.go/
// tokenizer.go dipercaya — kalau mel salah, transkrip akan "jalan" tapi
// hasilnya ngaco tanpa error yang terlihat (sama pola bahaya dgn peringatan
// normalisasi FFT di tts-go/spike/aec-poc).
func TestLogMelSpectrogramMatchesPython(t *testing.T) {
	b, err := os.ReadFile("testdata/mel_fixture.json")
	if err != nil {
		t.Skipf("testdata/mel_fixture.json tidak ada (%v)", err)
	}
	var fx melFixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}

	filters, err := LoadMelFilters("testdata/preprocessor_config.json")
	if err != nil {
		t.Fatalf("LoadMelFilters: %v", err)
	}

	data, nFrames := LogMelSpectrogram(fx.Audio, filters)

	wantFrames := fx.MelShape[1]
	if nFrames != wantFrames {
		t.Fatalf("nFrames = %d, want %d", nFrames, wantFrames)
	}
	if len(data) != len(fx.Mel) {
		t.Fatalf("len(data) = %d, want %d", len(data), len(fx.Mel))
	}

	var maxDiff float64
	var sumDiff float64
	for i, want := range fx.Mel {
		diff := math.Abs(data[i] - want)
		if diff > maxDiff {
			maxDiff = diff
		}
		sumDiff += diff
	}
	meanDiff := sumDiff / float64(len(fx.Mel))
	t.Logf("max abs diff: %.6f, mean abs diff: %.6f", maxDiff, meanDiff)
	if maxDiff > 1e-2 {
		t.Errorf("log-mel Go vs Python beda signifikan: max_diff=%.6f (toleransi 1e-2)", maxDiff)
	}
}

// TestLogMelSpectrogram_30sExactly3000Frames memverifikasi kasus krusial:
// audio 30 detik PERSIS (ChunkSamples) harus menghasilkan TEPAT 3000 frame
// — bukan 3001. Bug nyata yang pernah terjadi: torch.stft(center=True)
// natural menghasilkan 1+(len-NFFT)/hop frame, TAPI openai/whisper/audio.py
// eksplisit membuang frame TERAKHIR (`stft[..., :-1]`) sebelum dijadikan
// magnitudes. Lupakan trim ini dan input_features shape TIDAK cocok dgn
// model ONNX (yg statik expect [1,80,3000]) — gagal keras (shape mismatch),
// bukan silent, tapi tetap harus dicek eksplisit sbg regresi.
func TestLogMelSpectrogram_30sExactly3000Frames(t *testing.T) {
	b, err := os.ReadFile("testdata/mel_fixture.json")
	if err != nil {
		t.Skipf("testdata/mel_fixture.json tidak ada (%v)", err)
	}
	var fx melFixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if fx.Audio30Len == 0 {
		t.Skip("fixture lama tanpa field audio30_len — regenerate via gen_mel_fixture.py")
	}

	audio30 := make([]float32, fx.Audio30Len)
	copy(audio30, fx.Audio)

	filters, err := LoadMelFilters("testdata/preprocessor_config.json")
	if err != nil {
		t.Fatalf("LoadMelFilters: %v", err)
	}
	_, nFrames := LogMelSpectrogram(audio30, filters)
	if nFrames != fx.Mel30NFrames {
		t.Fatalf("nFrames = %d, want %d (dari Python)", nFrames, fx.Mel30NFrames)
	}
	if nFrames != 3000 {
		t.Fatalf("nFrames = %d, want 3000 (shape wajib model ONNX)", nFrames)
	}
}

func TestHannWindowPeriodic(t *testing.T) {
	w := hannWindowPeriodic(4)
	// Hann periodic N=4: w[n] = 0.5*(1-cos(2*pi*n/4))
	// w[0]=0, w[1]=0.5, w[2]=1, w[3]=0.5
	want := []float64{0, 0.5, 1, 0.5}
	for i, v := range want {
		if math.Abs(w[i]-v) > 1e-9 {
			t.Errorf("w[%d] = %v, want %v", i, w[i], v)
		}
	}
}

func TestReflectPad(t *testing.T) {
	audio := []float32{1, 2, 3, 4, 5}
	padded := reflectPad(audio, 2)
	// numpy.pad([1,2,3,4,5], 2, mode='reflect') = [3,2,1,2,3,4,5,4,3]
	want := []float64{3, 2, 1, 2, 3, 4, 5, 4, 3}
	if len(padded) != len(want) {
		t.Fatalf("len(padded) = %d, want %d", len(padded), len(want))
	}
	for i, v := range want {
		if padded[i] != v {
			t.Errorf("padded[%d] = %v, want %v", i, padded[i], v)
		}
	}
}

func TestPadOrTrimAudio(t *testing.T) {
	short := make([]float32, 100)
	for i := range short {
		short[i] = 1
	}
	out := PadOrTrimAudio(short)
	if len(out) != ChunkSamples {
		t.Fatalf("len(out) = %d, want %d", len(out), ChunkSamples)
	}
	if out[99] != 1 || out[100] != 0 {
		t.Error("padding seharusnya nol setelah audio asli, bukan mengubah audio asli")
	}

	long := make([]float32, ChunkSamples+1000)
	out2 := PadOrTrimAudio(long)
	if len(out2) != ChunkSamples {
		t.Fatalf("len(out2) = %d, want %d (harus dipotong)", len(out2), ChunkSamples)
	}
}
