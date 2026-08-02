package talkmode

import (
	"context"
	"fmt"

	"go-voice/llmhook"
	"go-voice/normalize"
	"go-voice/stt"
	"go-voice/tts"
)

// TurnDeps: dependency yang dibutuhkan satu giliran penuh (STT->LLM->TTS).
// Dikumpulkan jadi satu struct supaya Session bisa mem-passing-kan tanpa
// parameter panjang di tiap panggilan.
type TurnDeps struct {
	STT   *stt.Engine
	TTS   *tts.Engine
	Voice *tts.Voice
	Lang  string // "id" | "en", dipakai normalize.Normalize & tts SynthParams
	Seed  int64
	LLM   llmhook.Hook // boleh nil (mode echo: transkrip diucapkan ulang, TANPA LLM)
}

// RunTurn menjalankan SATU giliran penuh: audio ucapan user (sudah di-VAD-
// potong, pasca-AEC) -> STT -> (LLMHook ATAU echo balik transkrip) -> TTS ->
// PCM balasan siap diputar. Mengembalikan (transcript, reply, pcmReply, err).
//
// KETERBATASAN v1 (lihat llmhook/hook.go): krn LLMHook sinkron/blocking,
// fungsi ini TIDAK bisa dibatalkan di tengah jalan via ctx alone utk panggilan
// LLM yg sudah terlanjur berjalan (tergantung implementasi Hook itu sendiri
// menghormati ctx) — barge-in yg terjadi SAAT RunTurn berjalan hanya bisa
// membuang hasilnya begitu RunTurn selesai (lihat session.go).
func RunTurn(ctx context.Context, deps TurnDeps, history []llmhook.ChatMessage, userAudio []float32) (transcript, reply string, pcmReply []float32, err error) {
	transcript, err = deps.STT.Transcribe(userAudio, stt.DefaultTranscribeOptions())
	if err != nil {
		return "", "", nil, fmt.Errorf("STT: %w", err)
	}

	if deps.LLM != nil {
		reply, err = deps.LLM(ctx, history, transcript)
		if err != nil {
			return transcript, "", nil, fmt.Errorf("LLMHook: %w", err)
		}
	} else {
		// Mode echo (tanpa LLM, lihat llmhook/hook.go & keputusan desain):
		// ucapkan ulang transkrip apa adanya — berguna utk verifikasi
		// AEC+VAD+STT+TTS bisa jalan bersamaan tanpa loop, TANPA bergantung
		// LLM proxy eksternal.
		reply = transcript
	}

	norm := normalize.Normalize(reply, normalize.LevelFull, deps.Lang)
	pcmReply, err = deps.TTS.Synthesize(norm.Text, deps.Voice, tts.DefaultSynthParams(deps.Lang, deps.Seed))
	if err != nil {
		return transcript, reply, nil, fmt.Errorf("TTS: %w", err)
	}
	return transcript, reply, pcmReply, nil
}
