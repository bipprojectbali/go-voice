// Package stt: engine Whisper (STT) — model fine-tune Indonesia
// (cahya/whisper-medium-id, ONNX quantized asmud/cahya-whisper-medium-onnx).
//
// mel.go: log-mel spectrogram, port formula resmi OpenAI Whisper
// (whisper/audio.py log_mel_spectrogram). mel_filters (matriks 80x201)
// di-load LANGSUNG dari preprocessor_config.json — JANGAN dihitung ulang
// dari nol (rawan salah formula slaney/htk), sesuai temuan riset di plan.
package stt

import (
	"encoding/json"
	"fmt"
	"math"
	"os"

	"gonum.org/v1/gonum/dsp/fourier"
)

const (
	NFFT       = 400
	HopLength  = 160
	NMels      = 80
	SampleRate = 16000
	// ChunkSamples: 30 detik @16kHz — window Whisper native (n_samples resmi).
	ChunkSamples = SampleRate * 30
)

// MelFilters: matriks filterbank mel [NMels][NFFT/2+1], di-load dari
// preprocessor_config.json (bukan dihitung ulang — lihat catatan paket).
type MelFilters [][]float64

// preprocessorConfig: subset field yang dipakai dari preprocessor_config.json.
type preprocessorConfig struct {
	MelFilters  [][]float64 `json:"mel_filters"`
	NFFT        int         `json:"n_fft"`
	HopLength   int         `json:"hop_length"`
	SampleRate  int         `json:"sampling_rate"`
	FeatureSize int         `json:"feature_size"`
}

// LoadMelFilters membaca mel_filters dari preprocessor_config.json, sekaligus
// memverifikasi parameter (n_fft/hop_length/sampling_rate) COCOK dengan
// konstanta di atas — kalau model lain punya parameter beda, ini harus
// gagal jelas, bukan diam-diam salah.
func LoadMelFilters(path string) (MelFilters, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("baca %s: %w", path, err)
	}
	var cfg preprocessorConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.NFFT != NFFT {
		return nil, fmt.Errorf("preprocessor_config.json: n_fft=%d, kode ini wajib %d", cfg.NFFT, NFFT)
	}
	if cfg.HopLength != HopLength {
		return nil, fmt.Errorf("preprocessor_config.json: hop_length=%d, kode ini wajib %d", cfg.HopLength, HopLength)
	}
	if cfg.SampleRate != SampleRate {
		return nil, fmt.Errorf("preprocessor_config.json: sampling_rate=%d, kode ini wajib %d", cfg.SampleRate, SampleRate)
	}
	if len(cfg.MelFilters) != NMels {
		return nil, fmt.Errorf("preprocessor_config.json: mel_filters punya %d baris, wajib %d", len(cfg.MelFilters), NMels)
	}
	return MelFilters(cfg.MelFilters), nil
}

// LogMelSpectrogram menghitung log-mel spectrogram dari audio float32 [-1,1]
// mono @16kHz, mengembalikan matriks [NMels][nFrames] (row-major flat, akses
// via idx = mel*nFrames + frame — cocok dgn shape ONNX input_features
// [1, 80, nFrames]).
//
// Port PERSIS formula openai/whisper/audio.py:
//
//	window = hann(n_fft)  (periodic, BUKAN symmetric)
//	stft = STFT(audio, n_fft, hop_length, window, center=True, pad_mode=reflect)
//	magnitudes = |stft|^2
//	mel_spec = mel_filters @ magnitudes
//	log_spec = log10(clamp(mel_spec, min=1e-10))
//	log_spec = max(log_spec, log_spec.max() - 8.0)
//	log_spec = (log_spec + 4.0) / 4.0
//
// Verifikasi numerik vs fixture Python ada di mel_test.go (mel_fixture.json,
// diff toleransi <1e-4 — bukan <1e-5 spt FFT murni krn akumulasi beberapa
// tahap operasi floating-point).
func LogMelSpectrogram(audio []float32, filters MelFilters) (data []float64, nFrames int) {
	padded := reflectPad(audio, NFFT/2)
	// torch.stft(center=True) menghasilkan 1+(len(padded)-NFFT)/HopLength frame,
	// TAPI openai/whisper/audio.py membuang frame TERAKHIR secara eksplisit
	// (`stft[..., :-1]`) sebelum dijadikan magnitudes — utk audio 30s persis
	// (ChunkSamples), ini yang membuat hasil akhir PAS 3000 frame (bukan 3001).
	// Lupakan trim ini dan input_features shape tidak akan cocok dgn model
	// ONNX (yg statically expect 3000), gagal dgn error shape mismatch.
	nFrames = (1 + (len(padded)-NFFT)/HopLength) - 1

	window := hannWindowPeriodic(NFFT)
	fft := fourier.NewFFT(NFFT)

	// magnitudes: [NFFT/2+1][nFrames]
	nFreq := NFFT/2 + 1
	magnitudes := make([][]float64, nFreq)
	for i := range magnitudes {
		magnitudes[i] = make([]float64, nFrames)
	}

	frame := make([]float64, NFFT)
	for fIdx := 0; fIdx < nFrames; fIdx++ {
		start := fIdx * HopLength
		for i := 0; i < NFFT; i++ {
			frame[i] = padded[start+i] * window[i]
		}
		coeff := fft.Coefficients(nil, frame) // len = NFFT/2+1
		for k := 0; k < nFreq; k++ {
			re, im := real(coeff[k]), imag(coeff[k])
			magnitudes[k][fIdx] = re*re + im*im
		}
	}

	// mel_spec = mel_filters @ magnitudes  → [NMels][nFrames]
	data = make([]float64, NMels*nFrames)
	for m := 0; m < NMels; m++ {
		row := filters[m]
		for fIdx := 0; fIdx < nFrames; fIdx++ {
			var sum float64
			for k := 0; k < nFreq; k++ {
				sum += row[k] * magnitudes[k][fIdx]
			}
			data[m*nFrames+fIdx] = sum
		}
	}

	// log10(clamp(x, 1e-10)) → max(x, globalMax-8.0) → (x+4.0)/4.0
	var globalMax float64 = math.Inf(-1)
	for i, v := range data {
		lv := math.Log10(math.Max(v, 1e-10))
		data[i] = lv
		if lv > globalMax {
			globalMax = lv
		}
	}
	floor := globalMax - 8.0
	for i, v := range data {
		v = math.Max(v, floor)
		data[i] = (v + 4.0) / 4.0
	}
	return data, nFrames
}

// hannWindowPeriodic: Hann window PERIODIC (bukan symmetric) — sesuai
// torch.hann_window default (periodic=True), dipakai openai/whisper/audio.py.
// Beda dari Hann symmetric: w[n] = 0.5*(1-cos(2*pi*n/N)) (N, bukan N-1, di
// penyebut) — kalau salah pakai symmetric, hasil geser sedikit tanpa error
// yang jelas.
func hannWindowPeriodic(n int) []float64 {
	w := make([]float64, n)
	for i := 0; i < n; i++ {
		w[i] = 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(n)))
	}
	return w
}

// reflectPad melakukan padding reflect di kedua sisi sebanyak pad sample —
// sesuai torch.stft(..., center=True, pad_mode="reflect") default yang
// dipakai openai/whisper/audio.py (sama semantik numpy.pad(mode="reflect")).
// reflect TIDAK mengulang sample tepi (beda dari "symmetric"): utk input
// [1,2,3,4,5], reflect pad 2 menghasilkan [3,2,1,2,3,4,5,4,3] — bukan
// [1,1,2,3,4,5,5,4,3] (itu semantik "edge"/"symmetric").
//
// Formula (diverifikasi thd numpy.pad, lihat reflect_pad_test.go):
//
//	kiri:  out[p]         = orig[pad-p]        untuk p        = 0..pad-1
//	kanan: out[pad+n+i]   = orig[n-2-i]        untuk i        = 0..pad-1
func reflectPad(audio []float32, pad int) []float64 {
	n := len(audio)
	out := make([]float64, n+2*pad)
	for i := 0; i < n; i++ {
		out[pad+i] = float64(audio[i])
	}
	for p := 0; p < pad; p++ {
		srcLeft := pad - p
		if srcLeft >= 0 && srcLeft < n {
			out[p] = float64(audio[srcLeft])
		}
	}
	for i := 0; i < pad; i++ {
		srcRight := n - 2 - i
		if srcRight >= 0 && srcRight < n {
			out[pad+n+i] = float64(audio[srcRight])
		}
	}
	return out
}

// PadOrTrimAudio memastikan audio persis ChunkSamples panjang: potong bila
// lebih panjang, isi nol (silence) bila lebih pendek. Whisper native window
// 30 detik — v1 tidak pakai sliding-window canggih utk audio lebih panjang
// (lihat catatan chunk.go).
func PadOrTrimAudio(audio []float32) []float32 {
	if len(audio) >= ChunkSamples {
		return audio[:ChunkSamples]
	}
	out := make([]float32, ChunkSamples)
	copy(out, audio)
	return out
}
