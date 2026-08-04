package vad

import "testing"

// newTestBargeInDetector membuat BargeInDetector TANPA model ONNX (mic
// biarkan nil) — cukup utk menguji evaluateGate/evaluateEnergyGate murni,
// krn keduanya tidak menyentuh d.mic sama sekali.
func newTestBargeInDetector() *BargeInDetector {
	return &BargeInDetector{
		threshold:   SileroThreshold,
		consecutive: SileroConsecutive,
	}
}

// micRMSHigh/micRMSLow/farRMSTypical: nilai RMS akal sehat utk test murni --
// TIDAK perlu presisi dgn nilai produksi (FarEnergyRatio dkk), cuma perlu
// beda cukup jauh utk menguji logic gate scr independen dari tuning nilai
// sungguhan (yg diuji nyata terpisah, lihat CLAUDE.md).
const (
	micRMSHigh    = 0.5  // jauh di atas far-end & noise floor -- simulasi ucapan manusia sungguhan
	micRMSLow     = 0.01 // sebanding residual echo/noise -- TIDAK boleh trigger
	farRMSTypical = 0.05
)

func TestEvaluateGate_triggersAfterConsecutive(t *testing.T) {
	d := newTestBargeInDetector()
	d.farRMS = farRMSTypical

	// K-1 chunk di atas threshold: belum trigger.
	for i := 0; i < SileroConsecutive-1; i++ {
		if d.evaluateGate(0.95, micRMSHigh) {
			t.Fatalf("chunk ke-%d seharusnya belum trigger (butuh %d berturut)", i+1, SileroConsecutive)
		}
	}
	// Chunk ke-K: trigger.
	if !d.evaluateGate(0.95, micRMSHigh) {
		t.Fatal("chunk ke-K (consecutive) seharusnya trigger")
	}
}

func TestEvaluateGate_belowThresholdResetsStreak(t *testing.T) {
	d := newTestBargeInDetector()
	d.farRMS = farRMSTypical

	d.evaluateGate(0.95, micRMSHigh)
	d.evaluateGate(0.95, micRMSHigh)
	// Satu chunk hening (prob rendah, RMS rendah -- jeda alami napas di
	// tengah ucapan, BUKAN noise keras) — streak harus reset.
	d.evaluateGate(0.1, micRMSLow)
	// Butuh consecutive PENUH lagi dari sini, bukan lanjut dari streak lama.
	for i := 0; i < SileroConsecutive-1; i++ {
		if d.evaluateGate(0.95, micRMSHigh) {
			t.Fatalf("streak seharusnya reset stlh 1 chunk rendah, tapi trigger di chunk ke-%d", i+1)
		}
	}
	if !d.evaluateGate(0.95, micRMSHigh) {
		t.Fatal("chunk ke-K stlh reset seharusnya trigger")
	}
}

func TestEvaluateGate_lowEnergyBlocksTrigger(t *testing.T) {
	d := newTestBargeInDetector()
	d.farRMS = farRMSTypical

	// Prob Silero tinggi (spt residual echo TTS yg MEMANG dinilai "suara
	// manusia" oleh Silero) TAPI energi mic RENDAH (sebanding far-end/noise,
	// bukan ucapan manusia sungguhan) — barge-in TIDAK boleh trigger. Ini
	// kasus persis "residu echo yg keliru dianggap suara manusia" yg dicatat
	// sbg alasan energy guard WAJIB (lihat komentar bargein.go).
	for i := 0; i < SileroConsecutive+2; i++ {
		if d.evaluateGate(0.95, micRMSLow) {
			t.Fatal("energi mic rendah (spt residual echo) — barge-in TIDAK boleh trigger meski prob Silero tinggi")
		}
	}
}

func TestEvaluateGate_highFarRMSRequiresProportionallyHigherMic(t *testing.T) {
	d := newTestBargeInDetector()
	// far-end SEDANG KERAS (mis. AI baru mulai kalimat) — micRMS yg dulu
	// dianggap "tinggi" relatif far-end tenang, sekarang mungkin TIDAK cukup
	// kalau far-end jauh lebih keras dari micRMS * FarEnergyRatio.
	d.farRMS = micRMSHigh // far-end SAMA kerasnya dgn micRMS "tinggi" -- rasio tidak lolos
	for i := 0; i < SileroConsecutive+2; i++ {
		if d.evaluateGate(0.95, micRMSHigh) {
			t.Fatal("far-end sama keras dgn mic — rasio FarEnergyRatio tidak boleh lolos, jangan trigger")
		}
	}
}

func TestEvaluateGate_triggersAfterFarRMSDropsAndMicStaysHigh(t *testing.T) {
	d := newTestBargeInDetector()
	d.farRMS = micRMSHigh // far-end awalnya keras, gate tertutup (spt test di atas)
	d.evaluateGate(0.95, micRMSHigh)

	// far-end mereda (mis. jeda alami kalimat AI, ATAU AI selesai bicara) --
	// GATE TERBUKA SEGERA, bukan nunggu holdoff (beda kunci dari v1 lama:
	// tidak ada lagi timer, murni kondisi SAAT INI).
	d.farRMS = farRMSTypical
	for i := 0; i < SileroConsecutive-1; i++ {
		d.evaluateGate(0.95, micRMSHigh)
	}
	if !d.evaluateGate(0.95, micRMSHigh) {
		t.Fatal("setelah farRMS turun & mic tetap tinggi, barge-in seharusnya bisa trigger SEGERA")
	}
}

func TestEvaluateGate_noiseFloorAdaptsFromNonSpeechChunksOnly(t *testing.T) {
	d := newTestBargeInDetector()
	d.farRMS = 0 // isolasi syarat noise-floor, abaikan syarat far-end ratio

	// Noise konstan level sedang (mis. residual echo/dengung AC) diumpan
	// TERUS dgn prob Silero RENDAH (Silero benar menilai ini BUKAN ucapan
	// manusia) -- noise floor EMA harus naik mengikuti level ini.
	const sustainedNoise = 0.05
	for range 200 {
		d.evaluateGate(0.2, sustainedNoise) // prob < threshold -- kandidat noise floor
	}
	if d.micNoiseFloor <= 0 {
		t.Fatal("micNoiseFloor seharusnya teradaptasi dari chunk non-speech (bukan tetap nol)")
	}

	// Sekarang level SAMA (sustainedNoise) muncul TAPI dgn prob Silero
	// TINGGI (skenario hipotetis: false-positive Silero pd noise) -- floor
	// yg sudah teradaptasi ke level ini seharusnya MENOLAK trigger (energy
	// gate gagal krn micRMS tidak lagi "jauh di atas" floor-nya sendiri).
	for i := 0; i < SileroConsecutive+2; i++ {
		if d.evaluateGate(0.95, sustainedNoise) {
			t.Fatal("noise level yg SAMA dgn floor teradaptasi tidak boleh trigger (energy gate harus blokir)")
		}
	}
}

func TestEvaluateGate_noiseFloorDoesNotAdaptFromSpeechChunks(t *testing.T) {
	d := newTestBargeInDetector()
	d.farRMS = 0

	// Ucapan manusia sungguhan (prob tinggi, RMS tinggi) TIDAK boleh ikut
	// menaikkan noise floor -- kalau floor "mengejar" level ucapan itu
	// sendiri, ucapan berikutnya di level yg SAMA tidak akan lolos
	// MicNoiseMargin lagi (bug nyata yg diperbaiki, lihat komentar evaluateGate).
	for range 50 {
		d.evaluateGate(0.95, micRMSHigh)
	}
	if d.micNoiseFloor >= micRMSHigh {
		t.Fatalf("micNoiseFloor = %v tidak boleh naik mendekati micRMSHigh(%v) dari chunk speech", d.micNoiseFloor, micRMSHigh)
	}
}

func TestEvaluateGate_probMaxTracksAcrossCalls(t *testing.T) {
	d := newTestBargeInDetector()
	d.evaluateGate(0.3, micRMSLow)
	d.evaluateGate(0.7, micRMSLow)
	d.evaluateGate(0.2, micRMSLow)
	if d.ProbMax() != 0.7 {
		t.Fatalf("ProbMax() = %v, want 0.7", d.ProbMax())
	}
}

func TestBargeInDetector_resetClearsState(t *testing.T) {
	d := newTestBargeInDetector()
	d.farRMS = farRMSTypical
	d.evaluateGate(0.95, micRMSHigh)
	d.evaluateGate(0.95, micRMSHigh)

	// resetGateState() dipakai (bukan Reset()) krn test ini fokus menguji
	// logic gate-state murni. Nil-safety Reset() sendiri thd d.mic==nil
	// diuji terpisah di TestBargeInDetector_resetIsNilSafe di bawah.
	d.resetGateState()

	if d.probMax != 0 {
		t.Error("Reset() seharusnya nolkan probMax")
	}
	if d.streak != 0 {
		t.Error("Reset() seharusnya nolkan streak")
	}
	if d.farRMS != 0 {
		t.Error("Reset() seharusnya nolkan farRMS")
	}
	// Streak harus mulai dari nol lagi setelah reset (butuh consecutive
	// penuh dari titik ini, bukan lanjut dari streak lama).
	d.farRMS = farRMSTypical
	for i := 0; i < SileroConsecutive-1; i++ {
		if d.evaluateGate(0.95, micRMSHigh) {
			t.Fatal("streak seharusnya mulai dari nol setelah resetGateState")
		}
	}
	if !d.evaluateGate(0.95, micRMSHigh) {
		t.Fatal("setelah reset & consecutive penuh, barge-in seharusnya bisa trigger")
	}
}

// TestBargeInDetector_resetIsNilSafe memverifikasi Reset() TIDAK panic saat
// d.mic nil (skenario yg pernah terjadi: Reset() awalnya memanggil
// d.mic.Reset() tanpa nil-check, ketahuan lewat panic di test lain sebelum
// diperbaiki). Detector nyata (dari NewBargeInDetector) tidak pernah nil,
// tapi nil-safety tetap dijaga eksplisit sbg pertahanan berlapis.
func TestBargeInDetector_resetIsNilSafe(t *testing.T) {
	d := newTestBargeInDetector() // d.mic sengaja nil
	d.Reset()                     // TIDAK boleh panic
}
