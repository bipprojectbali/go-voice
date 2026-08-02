package vad

import "time"

// bargein.go: port Go dari bargein.py (project wibu-agent, dibaca sbg
// referensi arsitektur, TIDAK disalin) — deteksi barge-in (user menyela AI
// yg sedang bicara) di atas sinyal PASCA-AEC.
//
// Nilai konstanta di bawah adalah HASIL PENGUKURAN EMPIRIS (speaker+mic
// laptop nyata) di bargein.py — PORT NILAINYA, JANGAN TUNING ULANG DARI NOL:
//   - SileroThreshold=0.9, Consecutive=3 (~96ms bukti berturut): nol
//     false-trigger pd echo-murni, ucapan selalu terdeteksi.
//   - UseFarGuard=true (WAJIB, BUKAN opsional/off): koreksi penting dari
//     bargein.py — pengukuran PERTAMA (median prob echo=0.010) menyesatkan
//     krn diukur pd buffer TERAKUMULASI, bukan streaming nyata. Diukur
//     ULANG secara streaming (kondisi jalan sesungguhnya): median echo=0.143
//     TAPI p90=1.000 — pd ambang 0.90, 43.9% chunk echo LOLOS tanpa far-end
//     guard. Menaikkan ambang TIDAK menolong (Silero menilai "suara manusia"
//     scr umum, residu echo TTS MEMANG suara manusia). Far-end guard WAJIB.
const (
	SileroThreshold   = 0.9
	SileroConsecutive = 3
	FarThreshold      = 0.3
	FarHoldoff        = 600 * time.Millisecond
)

// BargeInDetector mendeteksi ucapan manusia di tengah playback AI, dgn
// penjaga ganda: mic terdengar spt ucapan (Silero prob >= threshold, K chunk
// berturut) DAN far-end SEDANG DIAM (tidak dlm holdoff sejak far-end
// terakhir terdeteksi aktif).
//
// Pakai:
//
//	det.Reset()                  // panggil saat AI mulai bicara
//	if det.Feed(micPascaAEC) { ... batalkan respons, buang playback ... }
//	det.FeedFar(farEndPCM)       // panggil paralel dgn audio yg diputar speaker
type BargeInDetector struct {
	mic *Detector // menilai mic pasca-AEC
	far *Detector // menilai referensi far-end

	threshold   float32
	farThresh   float32
	consecutive int

	streak         int
	probLast       float32
	probMax        float32
	farActiveUntil time.Time

	pendingMic []float32
	pendingFar []float32
}

// NewBargeInDetector membuat detector dgn DUA sesi Silero VAD terpisah (mic
// & far-end butuh state RNN independen — model & path yg sama boleh dipakai
// dua kali, tapi HARUS instance Detector terpisah).
func NewBargeInDetector(modelPath string) (*BargeInDetector, error) {
	mic, err := New(modelPath)
	if err != nil {
		return nil, err
	}
	far, err := New(modelPath)
	if err != nil {
		mic.Destroy()
		return nil, err
	}
	return &BargeInDetector{
		mic:         mic,
		far:         far,
		threshold:   SileroThreshold,
		farThresh:   FarThreshold,
		consecutive: SileroConsecutive,
	}, nil
}

// Destroy melepas kedua sesi ONNX internal.
func (d *BargeInDetector) Destroy() {
	d.mic.Destroy()
	d.far.Destroy()
}

// Reset mengembalikan state ke awal giliran baru (panggil saat AI mulai
// bicara) — state RNN kedua Detector, buffer, streak, dan farActiveUntil.
func (d *BargeInDetector) Reset() {
	if d.mic != nil {
		d.mic.Reset()
	}
	if d.far != nil {
		d.far.Reset()
	}
	d.resetGateState()
}

// resetGateState menolkan bagian state MURNI (bukan model ONNX) — dipisah
// dari Reset() supaya testable tanpa Detector nyata (lihat newTestBargeInDetector
// di bargein_test.go, yg sengaja membiarkan d.mic/d.far nil).
func (d *BargeInDetector) resetGateState() {
	d.streak = 0
	d.probMax = 0
	d.farActiveUntil = time.Time{}
	d.pendingMic = nil
	d.pendingFar = nil
}

// FeedFar mengumpankan referensi far-end (audio yg keluar speaker, 16kHz) —
// dipakai sbg penjaga kedua: kalau far-end SEDANG aktif, apa pun di mic
// kemungkinan besar echo, bukan user. Ukuran blok bebas (di-buffer internal
// jadi kelipatan ChunkSize).
func (d *BargeInDetector) FeedFar(pcm []float32) error {
	d.pendingFar = append(d.pendingFar, pcm...)
	for len(d.pendingFar) >= ChunkSize {
		chunk := d.pendingFar[:ChunkSize]
		prob, err := d.far.Process(chunk)
		if err != nil {
			return err
		}
		d.evaluateFarGate(prob, time.Now())
		d.pendingFar = d.pendingFar[ChunkSize:]
	}
	return nil
}

// evaluateFarGate: bagian far-end guard, dipisah spy testable murni.
func (d *BargeInDetector) evaluateFarGate(prob float32, now time.Time) {
	if prob >= d.farThresh {
		d.farActiveUntil = now.Add(FarHoldoff)
	}
}

// Feed mengumpankan audio mic PASCA-AEC. Return true kalau barge-in
// terdeteksi (K chunk berturut prob>=threshold DAN far-end sedang diam).
// Ukuran blok bebas (di-buffer internal jadi kelipatan ChunkSize).
func (d *BargeInDetector) Feed(pcm []float32) (bool, error) {
	d.pendingMic = append(d.pendingMic, pcm...)
	triggered := false
	for len(d.pendingMic) >= ChunkSize {
		chunk := d.pendingMic[:ChunkSize]
		prob, err := d.mic.Process(chunk)
		if err != nil {
			return false, err
		}
		if d.evaluateGate(prob, time.Now()) {
			triggered = true
		}
		d.pendingMic = d.pendingMic[ChunkSize:]
	}
	return triggered, nil
}

// evaluateGate: inti state machine gate (streak + far-end guard), DIPISAH
// dari Feed supaya testable murni (fake prob + fake time, tanpa model ONNX
// asli) — lihat bargein_test.go.
func (d *BargeInDetector) evaluateGate(prob float32, now time.Time) bool {
	d.probLast = prob
	if prob > d.probMax {
		d.probMax = prob
	}

	farQuiet := !now.Before(d.farActiveUntil)
	if prob >= d.threshold && farQuiet {
		d.streak++
		if d.streak >= d.consecutive {
			d.streak = 0
			return true
		}
	} else {
		d.streak = 0
	}
	return false
}

// ProbMax mengembalikan probabilitas maksimum yg terlihat sejak Reset()
// terakhir — berguna utk logging/debug (bandingkan dgn threshold).
func (d *BargeInDetector) ProbMax() float32 { return d.probMax }
