package vad

import "math"

// bargein.go: port Go dari bargein.py (project wibu-agent, dibaca sbg
// referensi arsitektur, TIDAK disalin) — deteksi barge-in (user menyela AI
// yg sedang bicara) di atas sinyal PASCA-AEC.
//
// Nilai konstanta di bawah adalah HASIL PENGUKURAN EMPIRIS (speaker+mic
// laptop nyata) — PORT NILAINYA, JANGAN TUNING ULANG DARI NOL:
//   - SileroThreshold=0.9, Consecutive=3 (~96ms bukti berturut): nol
//     false-trigger pd echo-murni, ucapan selalu terdeteksi (bargein.py).
//   - UseFarGuard=true (WAJIB, BUKAN opsional/off): far-end guard tetap
//     wajib — residu echo AEC BISA muncul di mic dan dikira ucapan manusia
//     (Silero menilai "suara manusia" scr umum, residu echo TTS MEMANG
//     suara manusia sintetis). TANPA guard, barge-in false-trigger terus
//     saat AI bicara.
//
// RIWAYAT DESAIN far-end guard (v1 -> v2, KENAPA berubah):
// v1 (holdoff berbasis waktu, Silero VAD far-end) terbukti GAGAL utk
// ucapan panjang lewat verifikasi langsung: prob Silero pd sinyal far-end
// TTS MURNI (bukan residual echo) tetap >= FarThreshold(0.3) di 73.9%
// chunk (99/134) sepanjang kalimat 4.3 detik -- krn far-end memang audio
// ucapan (walau sintetis), Silero MEMANG menilainya "speech" hampir
// terus-menerus. Akibatnya holdoff 600ms terus-menerus diperpanjang
// SELAMA AI bersuara, gate praktis TIDAK PERNAH terbuka utk ucapan
// panjang/kontinu -- user tidak bisa menyela AI yg sedang bicara lama.
// v2 (RMS real-time, di bawah) mengganti pertanyaan "apakah far-end
// SEDANG memutar sesuatu" (selalu true saat playback) jadi "apakah mic
// LEBIH KERAS dari yg wajar utk sekadar echo residual pasca-AEC SAAT INI"
// -- independen dari durasi ucapan AI, krn residual echo pasca-AEC (bukan
// far-end mentah) yg jadi acuan.
const (
	SileroThreshold   = 0.9
	SileroConsecutive = 3

	// FarEnergyRatio & MicNoiseMargin: dua syarat guard RMS, KEDUANYA harus
	// lolos (bukan salah satu) sebelum barge-in bisa trigger -- lihat
	// evaluateEnergyGate. Nilai AWAL diestimasi dari data mic+speaker nyata
	// yg SUDAH ada di repo (aec-smoke-clean.wav/aec-smoke-raw.wav, direkam
	// sebelum repo ini ada, dicatat -31dB reduksi echo di CLAUDE.md):
	// distribusi RMS per-chunk(512) mic PASCA-AEC saat far-end aktif TANPA
	// user bicara -- median=0.00040, p90=0.00707, max=0.08478 -- vs RMS
	// far-end reference (16kHz) -- median=0.00115, p90=0.07447. Rasio p90
	// residual/far-end ~9.5%. BUKAN NILAI FINAL -- WAJIB diverifikasi ulang
	// via uji nyata mic+speaker (lihat CLAUDE.md "Verifikasi sebelum klaim
	// selesai") krn: (a) sample lama itu skenario user DIAM total, bukan
	// user benar2 menyela (RMS ucapan manusia sungguhan blm terukur di sini),
	// (b) akustik ruangan/mic/speaker beda mesin bisa geser residual echo.
	FarEnergyRatio  = 3.0  // micRMS harus >= farRMS * rasio ini (far-end residual "wajar" pasca-AEC jauh < far-end mentah)
	MicNoiseMargin  = 6.0  // micRMS harus >= noise-floor mic (EMA) * margin ini
	NoiseFloorAlpha = 0.05 // laju adaptasi EMA noise-floor mic (lambat -- noise-floor ruangan brubah pelan)
)

// BargeInDetector mendeteksi ucapan manusia di tengah playback AI, dgn
// penjaga ganda: mic terdengar spt ucapan (Silero prob >= threshold, K
// chunk berturut) DAN energi mic pasca-AEC SAAT INI jauh di atas level yg
// wajar utk sekadar residual echo (RMS real-time, BUKAN Silero VAD far-end
// lagi -- lihat catatan riwayat desain di atas).
//
// Pakai:
//
//	det.Reset()                  // panggil saat AI mulai bicara
//	if det.Feed(micPascaAEC) { ... batalkan respons, buang playback ... }
//	det.FeedFar(farEndPCM)       // panggil paralel dgn audio yg diputar speaker
type BargeInDetector struct {
	mic *Detector // menilai mic pasca-AEC (Silero, TETAP dipakai -- lihat catatan riwayat desain)

	threshold   float32
	consecutive int

	streak   int
	probLast float32
	probMax  float32

	farRMS        float64 // RMS chunk far-end TERAKHIR (bukan holdoff -- nilai SAAT INI)
	micNoiseFloor float64 // EMA noise-floor mic pasca-AEC, diadaptasi TERUS (bukan cuma saat AI diam)

	pendingMic []float32
	pendingFar []float32
}

// NewBargeInDetector membuat detector dgn SATU sesi Silero VAD (mic) --
// far-end TIDAK LAGI pakai Silero (v2 far-end guard RMS, lihat catatan
// riwayat desain di atas) -- mengurangi satu sesi ONNX aktif dibanding v1
// (relevan krn talk-mode punya banyak session ONNX bersamaan, lihat
// CLAUDE.md soal SetIntraOpNumThreads/thread oversubscription).
func NewBargeInDetector(modelPath string) (*BargeInDetector, error) {
	mic, err := New(modelPath)
	if err != nil {
		return nil, err
	}
	return &BargeInDetector{
		mic:         mic,
		threshold:   SileroThreshold,
		consecutive: SileroConsecutive,
	}, nil
}

// Destroy melepas sesi ONNX internal.
func (d *BargeInDetector) Destroy() {
	d.mic.Destroy()
}

// Reset mengembalikan state ke awal giliran baru (panggil saat AI mulai
// bicara) — state RNN Detector mic, buffer, streak, farRMS. micNoiseFloor
// SENGAJA TIDAK direset (estimasi noise-floor ruangan seharusnya bertahan
// lintas giliran, bukan mulai dari nol tiap kali AI mulai bicara).
func (d *BargeInDetector) Reset() {
	if d.mic != nil {
		d.mic.Reset()
	}
	d.resetGateState()
}

// resetGateState menolkan bagian state MURNI (bukan model ONNX) — dipisah
// dari Reset() supaya testable tanpa Detector nyata (lihat newTestBargeInDetector
// di bargein_test.go, yg sengaja membiarkan d.mic nil).
func (d *BargeInDetector) resetGateState() {
	d.streak = 0
	d.probMax = 0
	d.farRMS = 0
	d.pendingMic = nil
	d.pendingFar = nil
}

// rms menghitung root-mean-square satu blok sample float32 [-1,1] — pola
// sama persis cmd/aec-smoke/main.go's rms() (regenerasi kecil di sini krn
// cmd/aec-smoke adalah tool debug, bukan package yg diimport).
func rms(s []float32) float64 {
	if len(s) == 0 {
		return 0
	}
	var sum float64
	for _, v := range s {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(s)))
}

// FeedFar mengumpankan referensi far-end (audio yg keluar speaker, 16kHz) —
// dipakai sbg penjaga kedua (RMS, bukan Silero VAD lagi): far-end RMS SAAT
// INI dibandingkan thd mic RMS di evaluateEnergyGate. Ukuran blok bebas
// (di-buffer internal jadi kelipatan ChunkSize, konsisten granularity dgn
// Feed meski TIDAK ada model ONNX yg mewajibkannya lagi -- supaya farRMS
// & micRMS diukur pd window waktu yg sebanding).
func (d *BargeInDetector) FeedFar(pcm []float32) error {
	d.pendingFar = append(d.pendingFar, pcm...)
	for len(d.pendingFar) >= ChunkSize {
		chunk := d.pendingFar[:ChunkSize]
		d.farRMS = rms(chunk)
		d.pendingFar = d.pendingFar[ChunkSize:]
	}
	return nil
}

// Feed mengumpankan audio mic PASCA-AEC. Return true kalau barge-in
// terdeteksi (K chunk berturut prob>=threshold DAN energi mic jauh di atas
// residual echo wajar). Ukuran blok bebas (di-buffer internal jadi
// kelipatan ChunkSize).
func (d *BargeInDetector) Feed(pcm []float32) (bool, error) {
	d.pendingMic = append(d.pendingMic, pcm...)
	triggered := false
	for len(d.pendingMic) >= ChunkSize {
		chunk := d.pendingMic[:ChunkSize]
		prob, err := d.mic.Process(chunk)
		if err != nil {
			return false, err
		}
		micRMS := rms(chunk)
		if d.evaluateGate(prob, micRMS) {
			triggered = true
		}
		d.pendingMic = d.pendingMic[ChunkSize:]
	}
	return triggered, nil
}

// evaluateGate: inti state machine gate (streak Silero + energy guard),
// DIPISAH dari Feed supaya testable murni (fake prob+RMS, tanpa model ONNX
// asli) — lihat bargein_test.go.
//
// micNoiseFloor HANYA diadaptasi dari chunk yg Silero SENDIRI nilai BUKAN
// speech (prob < threshold) — BUKAN tiap chunk tanpa syarat. Kalau floor
// ikut diadaptasi dari chunk speech (ucapan manusia sungguhan), floor akan
// "mengejar" level micRMS ucapan itu sendiri dlm beberapa chunk (walau
// alpha kecil, efeknya kumulatif tiap panggilan) — MicNoiseMargin jadi
// TIDAK PERNAH terlampaui lagi krn floor sudah naik setinggi ucapan yg
// SEHARUSNYA melewatinya. Bug nyata ditemukan lewat test (chunk consecutive
// ke-K gagal trigger krn floor sempat "terkontaminasi" microphone speech
// chunk sebelumnya dlm streak yg sama).
func (d *BargeInDetector) evaluateGate(prob float32, micRMS float64) bool {
	d.probLast = prob
	if prob > d.probMax {
		d.probMax = prob
	}

	energyGate := d.evaluateEnergyGate(micRMS)

	if prob < d.threshold {
		// Chunk ini BUKAN speech (menurut Silero) -- kandidat valid utk
		// noise floor (residual echo/napas/keheningan ruangan).
		if d.micNoiseFloor == 0 {
			d.micNoiseFloor = micRMS
		} else {
			d.micNoiseFloor = d.micNoiseFloor*(1-NoiseFloorAlpha) + micRMS*NoiseFloorAlpha
		}
	}

	if prob >= d.threshold && energyGate {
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

// evaluateEnergyGate: dua syarat energi, KEDUANYA harus lolos (lihat
// komentar const FarEnergyRatio/MicNoiseMargin) — dipisah spy testable
// murni dgn nilai farRMS/micNoiseFloor buatan.
func (d *BargeInDetector) evaluateEnergyGate(micRMS float64) bool {
	aboveFarResidual := micRMS >= d.farRMS*FarEnergyRatio
	aboveNoiseFloor := micRMS >= d.micNoiseFloor*MicNoiseMargin
	return aboveFarResidual && aboveNoiseFloor
}

// ProbMax mengembalikan probabilitas maksimum yg terlihat sejak Reset()
// terakhir — berguna utk logging/debug (bandingkan dgn threshold).
func (d *BargeInDetector) ProbMax() float32 { return d.probMax }
