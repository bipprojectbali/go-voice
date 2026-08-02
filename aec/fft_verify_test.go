package aec

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"gonum.org/v1/gonum/dsp/fourier"
)

// fftFixture: hasil np.fft.rfft/irfft dari Python (lihat komentar di
// TestRFFTMatchesNumpy), dipakai sbg ground truth untuk memverifikasi
// gonum/dsp/fourier menghasilkan angka yg SAMA (bukan cuma "tidak error") -
// krn kalau konvensi normalisasi/urutan beda, dB hasil akhir DTLN akan
// menyesatkan tanpa gejala yang terlihat.
type fftFixture struct {
	X    []float32 `json:"x"`
	XRe  []float32 `json:"X_real"`
	XIm  []float32 `json:"X_imag"`
	Mask []float32 `json:"mask"`
	Y    []float32 `json:"y"`
}

// TestRFFTMatchesNumpy memverifikasi fourier.NewFFT(512).Coefficients(x)
// menghasilkan real/imag yg sama dgn np.fft.rfft(x) untuk sinyal random yg
// SAMA (fixture di-generate sekali dari Python, lihat /tmp/fft_fixture.json
// - disalin manual ke testdata/ krn butuh python tf2onnx venv utk regenerate).
func TestRFFTMatchesNumpy(t *testing.T) {
	b, err := os.ReadFile("testdata/fft_fixture.json")
	if err != nil {
		t.Skipf("testdata/fft_fixture.json tidak ada (%v) - generate dulu via python numpy", err)
	}
	var fx fftFixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}

	n := len(fx.X)
	x64 := make([]float64, n)
	for i, v := range fx.X {
		x64[i] = float64(v)
	}

	fft := fourier.NewFFT(n)
	coeff := fft.Coefficients(nil, x64)

	if len(coeff) != len(fx.XRe) {
		t.Fatalf("len(coeff)=%d, want %d", len(coeff), len(fx.XRe))
	}
	var maxDiff float64
	for i, c := range coeff {
		dr := math.Abs(real(c) - float64(fx.XRe[i]))
		di := math.Abs(imag(c) - float64(fx.XIm[i]))
		if dr > maxDiff {
			maxDiff = dr
		}
		if di > maxDiff {
			maxDiff = di
		}
	}
	t.Logf("max abs diff rfft (gonum vs numpy): %.8f", maxDiff)
	if maxDiff > 1e-3 {
		t.Errorf("rfft gonum vs numpy beda signifikan: max_diff=%.6f", maxDiff)
	}
}

// TestIRFFTMatchesNumpy memverifikasi fft.Sequence (invers) dgn mask yg sama
// menghasilkan output yg sama dgn np.fft.irfft(X*mask).
func TestIRFFTMatchesNumpy(t *testing.T) {
	b, err := os.ReadFile("testdata/fft_fixture.json")
	if err != nil {
		t.Skipf("testdata/fft_fixture.json tidak ada (%v)", err)
	}
	var fx fftFixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}

	n := len(fx.X)
	x64 := make([]float64, n)
	for i, v := range fx.X {
		x64[i] = float64(v)
	}

	fft := fourier.NewFFT(n)
	coeff := fft.Coefficients(nil, x64)

	masked := make([]complex128, len(coeff))
	for i, c := range coeff {
		masked[i] = c * complex(float64(fx.Mask[i]), 0)
	}

	y := fft.Sequence(nil, masked)
	// gonum Sequence TIDAK dinormalisasi (unnormalized, sesuai dok package) -
	// sedang np.fft.irfft SUDAH dinormalisasi (dibagi n). Bagi manual di sini.
	for i := range y {
		y[i] /= float64(n)
	}

	if len(y) != len(fx.Y) {
		t.Fatalf("len(y)=%d, want %d", len(y), len(fx.Y))
	}
	var maxDiff float64
	for i, v := range y {
		d := math.Abs(v - float64(fx.Y[i]))
		if d > maxDiff {
			maxDiff = d
		}
	}
	t.Logf("max abs diff irfft (gonum vs numpy, setelah normalisasi manual /n): %.8f", maxDiff)
	if maxDiff > 1e-3 {
		t.Errorf("irfft gonum vs numpy beda signifikan: max_diff=%.6f", maxDiff)
	}
}
