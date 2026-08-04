package talkmode

import (
	"context"
	"errors"
	"time"

	"go-voice/llmhook"
)

// orchestration.go: orkestrasi giliran percakapan (STT->LLM->TTS + histori)
// — sisi orchestration-loop dari arsitektur Session (lihat komentar besar di
// session.go). Goroutine terpisah dari audio callback real-time & dari
// hopWorker (hop.go), boleh lambat/blocking.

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

// interruptedSuffix: ditambahkan ke Content histori assistant kalau
// playback-nya DISELA barge-in (bukan selesai normal) — supaya LLM
// berikutnya TAHU balasan sebelumnya tidak selesai, bukan berpura-pura
// utuh. Format suffix teks polos (BUKAN field struct baru di
// llmhook.ChatMessage) -- keputusan sadar: proxy OpenAI-compatible mana pun
// otomatis paham dari teks alami tanpa perlu dukungan field khusus, hindari
// llmhook/openai.go perlu logika serialisasi tambahan (lihat plan).
const interruptedSuffix = " [balasan ini disela oleh pengguna sebelum selesai]"

func (s *Session) processTurn(ctx context.Context, audio []float32) {
	transcript, reply, pcm, err := RunTurn(ctx, s.cfg.Turn, s.history, audio, s.cfg.OnLog)
	if errors.Is(err, ErrBackchannel) {
		// Kata pengisi ("hmm"/"oh"/dst, lihat isBackchannel di turn.go) --
		// BUKAN kegagalan, sengaja dilewati. Kembali Idle tanpa TTS/histori,
		// TANPA log "RunTurn error" (itu utk kegagalan sungguhan).
		s.setState(Idle)
		return
	}
	if err != nil {
		s.cfg.OnLog("[%s] RunTurn error: %v", time.Now().Format(timeStampFmt), err)
		s.setState(Idle)
		return
	}
	s.cfg.OnLog("user: %s", transcript)
	s.cfg.OnLog("ai: %s", reply)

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
	completed := s.waitPlaybackDone(ctx)
	s.speaker.SetDuckGain(1.0)

	// Histori ditambahkan SETELAH tahu completed/tidak -- BUKAN sebelum
	// playback dimulai (bug lama yg diperbaiki: histori sempat mencatat
	// balasan LENGKAP walau user cuma dengar sebagian krn barge-in,
	// membuat LLM berikutnya "mengira" giliran lama selesai utuh). Kalau
	// disela, tandai eksplisit dgn interruptedSuffix supaya LLM tahu
	// konteksnya -- re-generate berikutnya (dipicu speechEvents normal
	// begitu VAD deteksi user selesai bicara, lihat hop.go's handleBargeIn)
	// otomatis dapat histori yg akurat.
	s.history = append(s.history, buildTurnHistory(transcript, reply, completed)...)
}

// buildTurnHistory: bagian MURNI dari processTurn (penandaan histori) --
// dipisah demi testability, mirror pola evaluateSpeechGate/evaluateGate.
// TIDAK menyentuh s (Session) sama sekali, jadi bisa diuji tanpa model
// ONNX asli (beda dari processTurn penuh yg butuh TurnDeps.STT/TTS
// concrete struct, tidak bisa di-mock -- lihat komentar newTestSession).
func buildTurnHistory(transcript, reply string, completed bool) []llmhook.ChatMessage {
	assistantContent := reply
	if !completed {
		assistantContent = reply + interruptedSuffix
	}
	return []llmhook.ChatMessage{
		{Role: "user", Content: transcript},
		{Role: "assistant", Content: assistantContent},
	}
}

// waitPlaybackDone poll Speaker.Busy() + tail mute — kembali ke Idle setelah
// speaker benar2 diam selama cfg.MuteTailDur (ekor gema di udara). Return
// true kalau playback selesai NORMAL (tail-mute penuh terlewati), false
// kalau berhenti krn state berubah eksternal (barge-in, lihat hop.go's
// handleBargeIn) ATAU ctx dibatalkan -- dipakai processTurn utk menandai
// histori (lihat interruptedSuffix). BUKAN pelanggaran pola Speaker.Flush()
// yg SENGAJA tanpa return value (lihat TestSpeaker_flushDoesNotReturnValue)
// -- itu fungsi beda, alasan beda: Flush() dilarang return generation
// number krn pemanggil salah pakai (bug historis talk.py), fungsi INI
// mengembalikan bool status penyelesaian, bukan generation counter.
func (s *Session) waitPlaybackDone(ctx context.Context) bool {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	quietSince := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
			if s.getState() != Speaking {
				return false // sudah diubah state lain (mis. barge-in)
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
				return true
			}
		}
	}
}
