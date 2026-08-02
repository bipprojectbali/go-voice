package vad

import (
	"testing"
	"time"
)

// newTestBargeInDetector membuat BargeInDetector TANPA model ONNX (mic/far
// biarkan nil) — cukup utk menguji evaluateGate/evaluateFarGate murni, krn
// keduanya tidak menyentuh d.mic/d.far sama sekali.
func newTestBargeInDetector() *BargeInDetector {
	return &BargeInDetector{
		threshold:   SileroThreshold,
		farThresh:   FarThreshold,
		consecutive: SileroConsecutive,
	}
}

func TestEvaluateGate_triggersAfterConsecutive(t *testing.T) {
	d := newTestBargeInDetector()
	now := time.Now()

	// K-1 chunk di atas threshold: belum trigger.
	for i := 0; i < SileroConsecutive-1; i++ {
		if d.evaluateGate(0.95, now) {
			t.Fatalf("chunk ke-%d seharusnya belum trigger (butuh %d berturut)", i+1, SileroConsecutive)
		}
	}
	// Chunk ke-K: trigger.
	if !d.evaluateGate(0.95, now) {
		t.Fatal("chunk ke-K (consecutive) seharusnya trigger")
	}
}

func TestEvaluateGate_belowThresholdResetsStreak(t *testing.T) {
	d := newTestBargeInDetector()
	now := time.Now()

	d.evaluateGate(0.95, now)
	d.evaluateGate(0.95, now)
	// Satu chunk di bawah threshold — streak harus reset.
	d.evaluateGate(0.1, now)
	// Butuh consecutive PENUH lagi dari sini, bukan lanjut dari streak lama.
	for i := 0; i < SileroConsecutive-1; i++ {
		if d.evaluateGate(0.95, now) {
			t.Fatalf("streak seharusnya reset stlh 1 chunk rendah, tapi trigger di chunk ke-%d", i+1)
		}
	}
	if !d.evaluateGate(0.95, now) {
		t.Fatal("chunk ke-K stlh reset seharusnya trigger")
	}
}

func TestEvaluateGate_farEndGuardBlocksTrigger(t *testing.T) {
	d := newTestBargeInDetector()
	now := time.Now()

	// Far-end AKTIF (echo TTS masih terdengar) — mic prob tinggi TIDAK boleh
	// trigger, ini kasus persis "residu echo yg keliru dianggap suara manusia"
	// yg dicatat sbg alasan far-end guard WAJIB di bargein.py.
	d.evaluateFarGate(1.0, now) // far-end aktif, set holdoff
	for i := 0; i < SileroConsecutive+2; i++ {
		if d.evaluateGate(0.95, now) {
			t.Fatal("far-end SEDANG aktif (dlm holdoff) — barge-in TIDAK boleh trigger meski mic prob tinggi")
		}
	}
}

func TestEvaluateGate_triggersAfterFarHoldoffExpires(t *testing.T) {
	d := newTestBargeInDetector()
	now := time.Now()

	d.evaluateFarGate(1.0, now) // far-end aktif @ now, holdoff sampai now+600ms

	// Sebelum holdoff habis: masih diblokir.
	beforeExpiry := now.Add(FarHoldoff - time.Millisecond)
	if d.evaluateGate(0.95, beforeExpiry) {
		t.Fatal("sebelum holdoff habis, barge-in seharusnya masih diblokir")
	}

	// Setelah holdoff habis: gate terbuka lagi (butuh consecutive penuh dari sini).
	afterExpiry := now.Add(FarHoldoff + time.Millisecond)
	for i := 0; i < SileroConsecutive-1; i++ {
		d.evaluateGate(0.95, afterExpiry)
	}
	if !d.evaluateGate(0.95, afterExpiry) {
		t.Fatal("setelah holdoff habis, barge-in seharusnya bisa trigger lagi")
	}
}

func TestEvaluateGate_probMaxTracksAcrossCalls(t *testing.T) {
	d := newTestBargeInDetector()
	now := time.Now()
	d.evaluateGate(0.3, now)
	d.evaluateGate(0.7, now)
	d.evaluateGate(0.2, now)
	if d.ProbMax() != 0.7 {
		t.Fatalf("ProbMax() = %v, want 0.7", d.ProbMax())
	}
}

func TestBargeInDetector_resetClearsState(t *testing.T) {
	d := newTestBargeInDetector()
	now := time.Now()
	d.evaluateFarGate(1.0, now)
	d.evaluateGate(0.95, now)
	d.evaluateGate(0.95, now)

	// resetGateState() dipakai (bukan Reset()) krn test ini fokus menguji
	// logic gate-state murni. Nil-safety Reset() sendiri thd d.mic/d.far==nil
	// diuji terpisah di TestBargeInDetector_resetIsNilSafe di bawah.
	d.resetGateState()

	if d.probMax != 0 {
		t.Error("Reset() seharusnya nolkan probMax")
	}
	if d.streak != 0 {
		t.Error("Reset() seharusnya nolkan streak")
	}
	if !d.farActiveUntil.IsZero() {
		t.Error("Reset() seharusnya nolkan farActiveUntil")
	}
	// Far-end guard jg harus ter-reset: prob tinggi langsung sesudah Reset
	// tidak boleh diblokir oleh holdoff lama.
	for i := 0; i < SileroConsecutive-1; i++ {
		d.evaluateGate(0.95, now)
	}
	if !d.evaluateGate(0.95, now) {
		t.Fatal("setelah Reset(), far-end guard lama seharusnya tidak lagi berlaku")
	}
}

// TestBargeInDetector_resetIsNilSafe memverifikasi Reset() TIDAK panic saat
// d.mic/d.far nil (skenario yg pernah terjadi: Reset() awalnya memanggil
// d.mic.Reset() tanpa nil-check, ketahuan lewat panic di test lain sebelum
// diperbaiki). Detector nyata (dari NewBargeInDetector) tidak pernah nil,
// tapi nil-safety tetap dijaga eksplisit sbg pertahanan berlapis.
func TestBargeInDetector_resetIsNilSafe(t *testing.T) {
	d := newTestBargeInDetector() // d.mic, d.far sengaja nil
	d.Reset()                     // TIDAK boleh panic
}
