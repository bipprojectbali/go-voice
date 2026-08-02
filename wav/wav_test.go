package wav

import (
	"os"
	"testing"
)

func TestWriteReadMonoS16RoundTrip(t *testing.T) {
	samples := []int16{0, 100, -100, 32767, -32768, 42}
	path := t.TempDir() + "/roundtrip.wav"

	if err := WriteMonoS16(path, samples, 48000); err != nil {
		t.Fatalf("WriteMonoS16: %v", err)
	}
	got, rate, err := ReadMonoS16(path)
	if err != nil {
		t.Fatalf("ReadMonoS16: %v", err)
	}
	if rate != 48000 {
		t.Errorf("sample rate = %d, want 48000", rate)
	}
	if len(got) != len(samples) {
		t.Fatalf("len(got) = %d, want %d", len(got), len(samples))
	}
	for i := range samples {
		if got[i] != samples[i] {
			t.Errorf("sample[%d] = %d, want %d", i, got[i], samples[i])
		}
	}
}

func TestReadMonoS16_rejectsNonWav(t *testing.T) {
	path := t.TempDir() + "/notwav.wav"
	if err := os.WriteFile(path, []byte("bukan wav sama sekali"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadMonoS16(path); err == nil {
		t.Error("ReadMonoS16 harus gagal utk file bukan-WAV")
	}
}

func TestEncodeWav_writeWav_roundTrip(t *testing.T) {
	samples := []float32{0, 0.5, -0.5, 1, -1, 0.25}
	path := t.TempDir() + "/float.wav"
	if err := WriteWav(path, samples, 44100); err != nil {
		t.Fatalf("WriteWav: %v", err)
	}
	got, rate, err := ReadMonoS16(path)
	if err != nil {
		t.Fatalf("ReadMonoS16: %v", err)
	}
	if rate != 44100 {
		t.Errorf("sample rate = %d, want 44100", rate)
	}
	if len(got) != len(samples) {
		t.Fatalf("len(got) = %d, want %d", len(got), len(samples))
	}
}

func TestStreamWriter_seekableFile(t *testing.T) {
	path := t.TempDir() + "/stream.wav"
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	sw, err := NewStreamWriter(f, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if err := sw.Write([]float32{0.1, 0.2, 0.3}); err != nil {
		t.Fatal(err)
	}
	if err := sw.Write([]float32{-0.1, -0.2}); err != nil {
		t.Fatal(err)
	}
	if err := sw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	got, rate, err := ReadMonoS16(path)
	if err != nil {
		t.Fatalf("ReadMonoS16 stream result: %v", err)
	}
	if rate != 16000 {
		t.Errorf("sample rate = %d, want 16000", rate)
	}
	if len(got) != 5 {
		t.Fatalf("len(got) = %d, want 5 (header size harus di-patch benar)", len(got))
	}
}

func TestResampleLinear_upAndDown(t *testing.T) {
	in := make([]float32, 44100)
	up := ResampleLinear(in, 44100, 48000)
	if len(up) <= len(in) {
		t.Errorf("resample naik rate harus menambah sample, got %d <= %d", len(up), len(in))
	}
	down := ResampleLinear(in, 44100, 16000)
	if len(down) >= len(in) {
		t.Errorf("resample turun rate harus mengurangi sample, got %d >= %d", len(down), len(in))
	}
}

func TestResampleLinear_sameRateNoOp(t *testing.T) {
	in := []float32{1, 2, 3, 4}
	out := ResampleLinear(in, 16000, 16000)
	if len(out) != len(in) {
		t.Fatalf("same-rate harus no-op, len(out)=%d want %d", len(out), len(in))
	}
}

func TestS16ToF32_F32ToS16_roundTrip(t *testing.T) {
	in := []int16{0, 16384, -16384, 32767, -32768}
	f32 := S16ToF32(in)
	back := F32ToS16(f32)
	// Toleransi rounding kecil krn konversi bolak-balik float.
	for i := range in {
		diff := int(in[i]) - int(back[i])
		if diff < -1 || diff > 1 {
			t.Errorf("sample[%d]: in=%d back=%d, selisih terlalu besar", i, in[i], back[i])
		}
	}
}

func TestF32ToS16_clamps(t *testing.T) {
	out := F32ToS16([]float32{2.0, -2.0})
	if out[0] != 32767 {
		t.Errorf("nilai >1 harus clamp ke 32767, got %d", out[0])
	}
	if out[1] != -32767 {
		t.Errorf("nilai <-1 harus clamp ke -32767 (int16(-1*32767)), got %d", out[1])
	}
}
