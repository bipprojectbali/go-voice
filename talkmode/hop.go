package talkmode

import (
	"context"
	"runtime"
	"time"

	"go-voice/vad"
)

// hop.go: pemrosesan audio real-time per-hop — sisi mic-loop dari
// arsitektur Session (lihat komentar besar di session.go). onHop dipanggil
// di thread real-time CoreAudio; hopWorker+processHop mengerjakan
// AEC->VAD->BargeIn di goroutine terpisah.

// onHop: dipanggil dari audio callback REAL-TIME (audioio.DuplexStream) tiap
// persis aec.BlockShift sample terkumpul — LANGSUNG di thread real-time
// CoreAudio milik OS, BUKAN goroutine Go biasa (lihat NASEHAT.md). Kontrak
// audio API manapun (CoreAudio/WASAPI/ALSA): callback ini TIDAK BOLEH
// alokasi berat/blocking/panggilan cgo panjang — jadi HANYA menyalin
// mic/far (WAJIB, krn slice berbagi backing array dgn buffer internal
// hopBuffer, lihat audioio/hopbuffer.go) lalu kirim ke hopEvents, TIDAK
// memanggil AEC/VAD/BargeIn langsung (itu penyebab heap corruption
// intermiten yg pernah terjadi — 2-4 panggilan cgo ONNX + alokasi heap per
// 8ms di thread real-time). Kerja berat dikerjakan hopWorker.
func (s *Session) onHop(mic, far []float32) {
	pair := hopPair{
		mic: append([]float32(nil), mic...),
		far: append([]float32(nil), far...),
	}
	select {
	case s.hopEvents <- pair:
	default:
		// hopWorker lebih lambat dari laju hop masuk — buang hop TERLAMA
		// (bukan hop baru ini) supaya worker selalu mengejar audio TERBARU,
		// bukan antrian yg makin lama makin telat. LOG, jangan diam-diam
		// (kontrak project: drop harus kelihatan, lihat NASEHAT.md).
		select {
		case <-s.hopEvents:
			s.cfg.OnLog("hopEvents penuh, hop terlama dibuang (hopWorker tertinggal)")
		default:
		}
		select {
		case s.hopEvents <- pair:
		default:
		}
	}
}

// hopWorker: goroutine terpisah dari thread audio real-time, mengerjakan
// AEC->VAD->BargeIn per hop yg diterima dari onHop via hopEvents. Dikunci ke
// satu OS thread (runtime.LockOSThread) supaya Go scheduler TIDAK memindah
// goroutine ini ke thread lain di tengah panggilan cgo panjang ke ONNX
// Runtime (state cgo per-thread bisa korup kalau goroutine berpindah thread
// saat cgo call sedang berjalan — lihat NASEHAT.md).
func (s *Session) hopWorker(ctx context.Context) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.hopDone)
	for {
		select {
		case <-ctx.Done():
			return
		case pair := <-s.hopEvents:
			s.processHop(pair.mic, pair.far)
		}
	}
}

// processHop: kerja berat AEC->VAD->BargeIn utk satu hop — dipindah dari
// onHop (lihat komentar hopWorker) TANPA mengubah logika/urutan aslinya.
func (s *Session) processHop(mic, far []float32) {
	// ListenTimeout dicek PALING AWAL (SEBELUM AEC.Process) -- sengaja:
	// kalau memang mau drop-turn krn timeout, tidak perlu buang komputasi
	// AEC dulu (AEC.Process adalah panggilan cgo ONNX, bukan murah). Cabang
	// ini jg return SEBELUM state lain dicek krn kondisinya independen dari
	// hasil AEC/VAD.
	if s.getState() == Listening && !s.listenSince.IsZero() && time.Since(s.listenSince) >= s.cfg.ListenTimeout {
		// Listening pasca-barge-in (lihat handleBargeIn) tanpa ucapan
		// susulan sampai ListenTimeout terlewati -- drop turn, kembali Idle.
		// Port konsep dari riset pembanding (telnyx-onset: "drop the turn
		// entirely if nothing was spoken") -- mitigasi kasus tepi false-
		// trigger barge-in (RMS energy guard, lihat vad/bargein.go, nilai
		// blm final) yg TIDAK diikuti ucapan sungguhan, supaya sesi tidak
		// menggantung selamanya di Listening.
		s.cfg.OnLog("timeout menunggu ucapan pasca-interupsi (%v) — kembali diam", s.cfg.ListenTimeout)
		s.speechActive = false
		s.speechBuf = nil
		s.silenceSince = time.Time{}
		s.listenSince = time.Time{}
		s.setState(Idle)
		return
	}

	cleaned, err := s.cfg.AEC.Process(mic, far)
	if err != nil {
		s.cfg.OnLog("aec.Process error: %v", err)
		return
	}

	state := s.getState()

	if state == Speaking {
		// Barge-in check: mic (pasca-AEC) dibandingkan thd far-end (yg sedang
		// diputar) — dua penjaga (Silero prob + energy guard real-time),
		// lihat vad/bargein.go.
		if err := s.cfg.BargeIn.FeedFar(far); err != nil {
			s.cfg.OnLog("BargeIn.FeedFar error: %v", err)
		}
		triggered, err := s.cfg.BargeIn.Feed(cleaned)
		if err != nil {
			s.cfg.OnLog("BargeIn.Feed error: %v", err)
		} else if triggered {
			s.handleBargeIn()
		}
		return
	}

	// Idle/Listening: VAD deteksi speech start/stop pd sinyal pasca-AEC.
	// vad.Detector.Process mewajibkan persis vad.ChunkSize(512) sample per
	// panggilan, sedang processHop dipanggil tiap aec.BlockShift(128) sample —
	// akumulasi dulu ke vadPending sebelum panggil Process (lihat komentar
	// field vadPending di session.go).
	s.vadPending = append(s.vadPending, cleaned...)
	for len(s.vadPending) >= vad.ChunkSize {
		chunk := s.vadPending[:vad.ChunkSize]
		s.vadPending = s.vadPending[vad.ChunkSize:]

		prob, err := s.cfg.VAD.Process(chunk)
		if err != nil {
			s.cfg.OnLog("VAD.Process error: %v", err)
			continue
		}

		if s.evaluateSpeechGate(chunk, prob, time.Now()) {
			// Hangover terlewati -- giliran user selesai, kirim ke
			// orchestration-loop. s.speechBuf SUDAH diisi lengkap oleh
			// evaluateSpeechGate (termasuk jeda dalam hangover).
			s.listenSince = time.Time{} // ucapan diterima -- batalkan ListenTimeout pasca-barge-in (kalau sedang berjalan)
			s.setState(Processing)
			buf := s.speechBuf
			s.speechBuf = nil
			select {
			case s.speechEvents <- buf:
			default:
				s.cfg.OnLog("speechEvents penuh, ucapan dibuang (orchestration-loop belum selesai giliran sebelumnya)")
				s.setState(Idle)
			}
		}
	}
}

// evaluateSpeechGate: state machine speech-start/stop MURNI (tanpa I/O
// channel) -- dipisah dari processHop demi testability, mirror pola
// evaluateGate di vad/bargein.go (yg BISA diuji dgn fake prob+time TANPA
// model ONNX asli). Memutasi s.speechActive/s.speechBuf/s.silenceSince.
//
// chunk diakumulasi ke s.speechBuf SELALU saat speechActive (termasuk
// SELAMA hangover, bukan hanya saat prob di atas threshold) -- supaya jeda
// alami di tengah kalimat (koma, napas, konsonan lemah) ikut terekam
// sbg bagian ucapan yg sama, bukan dibuang begitu satu chunk turun di
// bawah threshold (bug nyata yg diperbaiki -- lihat SpeechHangover di
// session.go).
//
// Return true kalau hangover TERLEWATI di panggilan ini -- giliran user
// dianggap selesai, s.speechBuf SUDAH lengkap & siap diambil-alih caller
// (di-nil-kan setelahnya oleh processHop, BUKAN di sini -- supaya fungsi
// ini tetap murni-testable tanpa perlu mock channel speechEvents).
func (s *Session) evaluateSpeechGate(chunk []float32, prob float32, now time.Time) bool {
	const vadThreshold = 0.5 // ambang deteksi speech-start/stop (BEDA dari SileroThreshold barge-in 0.9 — ini deteksi giliran normal, bukan gate anti-echo)

	if prob >= vadThreshold {
		if !s.speechActive {
			s.speechActive = true
			s.setState(Listening)
		}
		s.speechBuf = append(s.speechBuf, chunk...)
		s.silenceSince = time.Time{} // reset hangover -- speech berlanjut lagi
		return false
	}

	if !s.speechActive {
		return false // belum pernah mulai bicara -- chunk hening diabaikan
	}

	// speechActive tapi chunk ini di bawah threshold -- TETAP rekam (lihat
	// komentar fungsi di atas), evaluasi hangover.
	s.speechBuf = append(s.speechBuf, chunk...)
	if s.silenceSince.IsZero() {
		s.silenceSince = now
		return false
	}
	if now.Sub(s.silenceSince) < s.cfg.SpeechHangover {
		return false
	}

	// Hangover penuh terlewati -- giliran selesai.
	s.speechActive = false
	s.silenceSince = time.Time{}
	return true
}

// handleBargeIn: dipanggil dari processHop (hopWorker, BUKAN lagi thread
// real-time sejak pemindahan kerja berat keluar dari onHop — lihat
// NASEHAT.md) saat BargeIn.Feed trigger. Flush() antrian speaker + reset
// status, TIDAK membatalkan LLMHook yg mungkin sedang in-flight di
// orchestration-loop (lihat keterbatasan v1 di llmhook/hook.go & turn.go).
//
// State jadi Listening (BUKAN Idle) — user SEDANG terbukti bicara SAAT
// trigger (K=3 chunk consecutive Silero+energy gate lolos), jadi giliran
// user SUDAH dimulai scr implisit, bukan menunggu VAD normal deteksi mulai
// dari nol lagi. speechBuf mulai KOSONG dari titik ini (audio yg memicu
// trigger ada di buffer internal BargeInDetector.mic, PAKAI STATE RNN
// TERPISAH dari s.cfg.VAD yg dipakai speech-detection normal -- tidak bisa
// dipindah begitu saja) -- kehilangan ~96ms audio pemicu trigger DITERIMA
// (itu cuma bukti "ada suara", bukan konten ucapan penuh; VAD normal via
// processHop lanjut merekam SISA ucapan user yg sedang berlangsung ke
// speechBuf mulai chunk berikutnya). listenSince dicatat di sini supaya
// processHop bisa timeout kalau ternyata TIDAK ada ucapan susulan (lihat
// ListenTimeout di session.go & pengecekan di processHop).
func (s *Session) handleBargeIn() {
	s.cfg.OnLog("barge-in terdeteksi — playback dibuang, mendengarkan interupsi")
	s.speaker.Flush()
	s.speaker.SetDuckGain(1.0) // lepas ducking - waitPlaybackDone di processTurn mungkin terpotong barge-in ini
	s.cfg.BargeIn.Reset()
	s.speechActive = true
	s.speechBuf = nil
	s.silenceSince = time.Time{}
	s.listenSince = time.Now()
	s.setState(Listening)
}
