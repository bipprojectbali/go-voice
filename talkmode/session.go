package talkmode

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go-voice/aec"
	"go-voice/audioio"
	"go-voice/llmhook"
	"go-voice/vad"
)

// SessionConfig: parameter Session (audio I/O + AEC + VAD + turn deps).
type SessionConfig struct {
	AEC         *aec.AEC
	VAD         *vad.Detector        // VAD deteksi speech-start/stop (giliran user bicara)
	BargeIn     *vad.BargeInDetector // barge-in pasca-AEC (giliran AI sedang bicara)
	Turn        TurnDeps
	DuckGain    float32                          // skala playback saat status Speaking, DEFAULT 0.5 (lihat talk.py DUCK_GAIN — nilai empiris, jangan ubah tanpa data)
	MuteTailDur time.Duration                    // ekor gema setelah speaker benar2 diam sebelum status kembali ke Idle, DEFAULT 400ms (lihat talk.py MUTE_TAIL)
	OnLog       func(format string, args ...any) // opsional, default: diam
}

// DefaultDuckGain & DefaultMuteTail: nilai empiris dari talk.py (jangan
// tuning ulang dari nol — lihat komentar talk.py DUCK_GAIN/MUTE_TAIL).
const (
	DefaultDuckGain = 0.5
	DefaultMuteTail = 400 * time.Millisecond
)

// Session mengorkestrasi satu sesi percakapan full-duplex: satu goroutine
// audio I/O (via audioio.DuplexStream, dipanggil dari callback real-time)
// yg mem-feed AEC+VAD+BargeIn, dan satu goroutine orchestration yg menjalankan
// RunTurn saat VAD mendeteksi user selesai bicara. Idiom Go (channel event)
// menggantikan 3 "task" asyncio talk.py (mic-loop/speaker-loop/orchestration-
// loop) — di sini speaker-loop MELEBUR ke dalam callback audioio (Speaker.Pull
// dipanggil langsung sbg pullPCM), jadi cukup 2 goroutine eksplisit: audio
// callback (bukan goroutine kita, tapi thread real-time miliknya
// sendiri) + orchestration-loop.
type Session struct {
	cfg     SessionConfig
	stream  *audioio.DuplexStream
	speaker *Speaker
	history []llmhook.ChatMessage

	mu    sync.Mutex
	state TurnState

	speechEvents chan []float32 // audio ucapan user (lengkap, dipotong VAD) -> orchestration-loop
	speechBuf    []float32      // akumulasi audio user SELAMA status Listening
	speechActive bool

	// vadPending: akumulasi hop AEC (aec.BlockShift=128 sample) sampai cukup
	// vad.ChunkSize=512 sample utk dikirim ke VAD.Process — DUA GRANULARITY
	// BEDA (AEC 8ms vs VAD 32ms) yg wajib disatukan di sini, krn
	// vad.Detector.Process (BEDA dari vad.BargeInDetector.Feed yg sudah
	// buffering internal sendiri) mewajibkan persis ChunkSize per panggilan.
	vadPending []float32

	cancel context.CancelFunc
	done   chan struct{}
}

// NewSession menyiapkan audio I/O duplex + wiring internal (BELUM Start).
func NewSession(cfg SessionConfig) (*Session, error) {
	if cfg.DuckGain == 0 {
		cfg.DuckGain = DefaultDuckGain
	}
	if cfg.MuteTailDur == 0 {
		cfg.MuteTailDur = DefaultMuteTail
	}
	if cfg.OnLog == nil {
		cfg.OnLog = func(string, ...any) {}
	}

	s := &Session{
		cfg:          cfg,
		speaker:      NewSpeaker(),
		speechEvents: make(chan []float32, 4),
		done:         make(chan struct{}),
	}

	stream, err := audioio.NewDuplexStream(audioio.DuplexConfig{
		SampleRate: aec.SampleRate, // 16000, sama dgn vad.SampleRate & stt.SampleRate
		HopSize:    aec.BlockShift, // 128 sample/8ms — AEC yg menentukan granularity hop
		OnHop:      s.onHop,
	}, s.speaker.Pull)
	if err != nil {
		return nil, fmt.Errorf("NewDuplexStream: %w", err)
	}
	s.stream = stream
	return s, nil
}

// Start memulai audio I/O + orchestration-loop. ctx dipakai utk cancellation
// bersih (mis. Ctrl+C) — dibagikan ke llmhook.Hook lewat RunTurn.
func (s *Session) Start(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel

	if err := s.stream.Start(); err != nil {
		cancel()
		return fmt.Errorf("stream.Start: %w", err)
	}

	go s.orchestrationLoop(runCtx)
	return nil
}

// Stop menghentikan audio I/O + orchestration-loop, membebaskan semua resource.
func (s *Session) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	_ = s.stream.Stop()
	s.stream.Close()
	<-s.done
}

// onHop: dipanggil dari audio callback REAL-TIME (audioio.DuplexStream) tiap
// persis aec.BlockShift sample terkumpul. HARUS cepat (tidak boleh blocking
// lama) — kerja berat (STT/LLM/TTS) dilempar ke orchestration-loop via
// channel, bukan dikerjakan di sini.
func (s *Session) onHop(mic, far []float32) {
	cleaned, err := s.cfg.AEC.Process(mic, far)
	if err != nil {
		s.cfg.OnLog("aec.Process error: %v", err)
		return
	}

	state := s.getState()

	if state == Speaking {
		// Barge-in check: mic (pasca-AEC) dibandingkan thd far-end (yg sedang
		// diputar) — dua penjaga (Silero prob + far-end guard), lihat vad/bargein.go.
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
	// panggilan, sedang onHop dipanggil tiap aec.BlockShift(128) sample —
	// akumulasi dulu ke vadPending sebelum panggil Process (lihat komentar
	// field vadPending di atas).
	s.vadPending = append(s.vadPending, cleaned...)
	for len(s.vadPending) >= vad.ChunkSize {
		chunk := s.vadPending[:vad.ChunkSize]
		s.vadPending = s.vadPending[vad.ChunkSize:]

		prob, err := s.cfg.VAD.Process(chunk)
		if err != nil {
			s.cfg.OnLog("VAD.Process error: %v", err)
			continue
		}
		const vadThreshold = 0.5 // ambang deteksi speech-start/stop (BEDA dari SileroThreshold barge-in 0.9 — ini deteksi giliran normal, bukan gate anti-echo)

		if prob >= vadThreshold {
			if !s.speechActive {
				s.speechActive = true
				s.setState(Listening)
			}
			s.speechBuf = append(s.speechBuf, chunk...)
		} else if s.speechActive {
			// Speech berhenti — kirim ke orchestration-loop utk diproses.
			s.speechActive = false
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

// handleBargeIn: dipanggil dari onHop (audio callback) saat BargeIn.Feed
// trigger. HARUS cepat — cuma Flush() antrian speaker + reset status, TIDAK
// membatalkan LLMHook yg mungkin sedang in-flight di orchestration-loop
// (lihat keterbatasan v1 di llmhook/hook.go & turn.go).
func (s *Session) handleBargeIn() {
	s.cfg.OnLog("barge-in terdeteksi — playback dibuang")
	s.speaker.Flush()
	s.speaker.SetDuckGain(1.0) // lepas ducking - waitPlaybackDone di processTurn mungkin terpotong barge-in ini
	s.cfg.BargeIn.Reset()
	s.setState(Idle)
}

func (s *Session) getState() TurnState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *Session) setState(st TurnState) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
}

// orchestrationLoop: goroutine terpisah dari audio callback real-time —
// menjalankan RunTurn (STT->LLM->TTS, boleh lambat) tiap kali speechEvents
// menerima audio ucapan lengkap. Port dari talk.py's orchestration task.
func (s *Session) orchestrationLoop(ctx context.Context) {
	defer close(s.done)
	for {
		select {
		case <-ctx.Done():
			return
		case audio := <-s.speechEvents:
			s.processTurn(ctx, audio)
		}
	}
}

func (s *Session) processTurn(ctx context.Context, audio []float32) {
	transcript, reply, pcm, err := RunTurn(ctx, s.cfg.Turn, s.history, audio)
	if err != nil {
		s.cfg.OnLog("RunTurn error: %v", err)
		s.setState(Idle)
		return
	}
	s.cfg.OnLog("user: %s", transcript)
	s.cfg.OnLog("ai: %s", reply)

	s.history = append(s.history,
		llmhook.ChatMessage{Role: "user", Content: transcript},
		llmhook.ChatMessage{Role: "assistant", Content: reply})

	gen := s.speaker.Gen()
	s.speaker.Feed(pcm, gen)
	s.cfg.BargeIn.Reset()
	s.setState(Speaking)
	// Ducking: kecilkan playback SELAMA status Speaking supaya AEC+Silero VAD
	// bekerja lebih baik mendeteksi barge-in (nilai empiris talk.py DUCK_GAIN,
	// lihat komentar Speaker.SetDuckGain). Dilepas kembali ke 1.0 begitu
	// playback benar2 selesai (waitPlaybackDone di bawah).
	s.speaker.SetDuckGain(s.cfg.DuckGain)

	// Tunggu playback BENAR2 selesai (bukan sekadar "TTS sudah di-generate")
	// sebelum kembali ke Idle — port dari talk.py's tunggu_playback (catatan
	// penting: response.done server != speaker selesai memutar, bisa beda
	// beberapa detik. Status HARUS mengikuti playback nyata, bukan sinyal
	// "teks sudah jadi").
	s.waitPlaybackDone(ctx)
	s.speaker.SetDuckGain(1.0)
}

// waitPlaybackDone poll Speaker.Busy() + tail mute — kembali ke Idle setelah
// speaker benar2 diam selama cfg.MuteTailDur (ekor gema di udara).
func (s *Session) waitPlaybackDone(ctx context.Context) {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	quietSince := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.getState() != Speaking {
				return // sudah diubah state lain (mis. barge-in)
			}
			if s.speaker.Busy() {
				quietSince = time.Time{}
				continue
			}
			if quietSince.IsZero() {
				quietSince = time.Now()
			}
			if time.Since(quietSince) >= s.cfg.MuteTailDur {
				s.setState(Idle)
				return
			}
		}
	}
}
