package talkmode

import (
	"context"
	"fmt"
	"time"

	"go-voice/aec"
	"go-voice/llmhook"
	"go-voice/normalize"
	"go-voice/stt"
	"go-voice/tts"
	"go-voice/wav"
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

// timeStampFmt: format timestamp wall-clock utk log per-tahap RunTurn —
// jam:menit:detik.milidetik, cukup presisi utk diagnosis latensi giliran
// (mis. bug STT ~9.8s/giliran tanpa KV-cache, lihat CLAUDE.md) tanpa
// tanggal penuh (log ini utk sesi interaktif, bukan arsip lintas hari).
const timeStampFmt = "15:04:05.000"

// RunTurn menjalankan SATU giliran penuh: audio ucapan user (sudah di-VAD-
// potong, pasca-AEC) -> STT -> (LLMHook ATAU echo balik transkrip) -> TTS ->
// PCM balasan siap diputar. Mengembalikan (transcript, reply, pcmReply, err).
// onLog (boleh nil = diam) menerima log timestamp+durasi TIAP tahap saat
// tahap itu SELESAI — berguna mendiagnosis giliran mana yg lambat (STT vs
// LLM vs TTS) tanpa harus menambah instrumentasi ad-hoc tiap kali dibutuhkan.
//
// KETERBATASAN v1 (lihat llmhook/hook.go): krn LLMHook sinkron/blocking,
// fungsi ini TIDAK bisa dibatalkan di tengah jalan via ctx alone utk panggilan
// LLM yg sudah terlanjur berjalan (tergantung implementasi Hook itu sendiri
// menghormati ctx) — barge-in yg terjadi SAAT RunTurn berjalan hanya bisa
// membuang hasilnya begitu RunTurn selesai (lihat session.go).
func RunTurn(ctx context.Context, deps TurnDeps, history []llmhook.ChatMessage, userAudio []float32, onLog func(format string, args ...any)) (transcript, reply string, pcmReply []float32, err error) {
	if onLog == nil {
		onLog = func(string, ...any) {}
	}
	turnStart := time.Now()

	sttStart := time.Now()
	transcript, err = deps.STT.Transcribe(userAudio, stt.DefaultTranscribeOptions())
	if err != nil {
		return "", "", nil, fmt.Errorf("STT: %w", err)
	}
	onLog("[%s] STT selesai (%.2fs): %q", time.Now().Format(timeStampFmt), time.Since(sttStart).Seconds(), transcript)

	if deps.LLM != nil {
		llmStart := time.Now()
		reply, err = deps.LLM(ctx, history, transcript)
		if err != nil {
			return transcript, "", nil, fmt.Errorf("LLMHook: %w", err)
		}
		onLog("[%s] LLM selesai (%.2fs)", time.Now().Format(timeStampFmt), time.Since(llmStart).Seconds())
	} else {
		// Mode echo (tanpa LLM, lihat llmhook/hook.go & keputusan desain):
		// ucapkan ulang transkrip apa adanya — berguna utk verifikasi
		// AEC+VAD+STT+TTS bisa jalan bersamaan tanpa loop, TANPA bergantung
		// LLM proxy eksternal.
		reply = transcript
	}

	ttsStart := time.Now()
	norm := normalize.Normalize(reply, normalize.LevelFull, deps.Lang)
	pcmReply, err = deps.TTS.Synthesize(norm.Text, deps.Voice, tts.DefaultSynthParams(deps.Lang, deps.Seed))
	if err != nil {
		return transcript, reply, nil, fmt.Errorf("TTS: %w", err)
	}
	onLog("[%s] TTS selesai (%.2fs)", time.Now().Format(timeStampFmt), time.Since(ttsStart).Seconds())

	// TTS Supertonic output NATIVE 44100Hz (lihat tts.json "ae.sample_rate"),
	// tapi seluruh device audio duplex talk-mode berjalan di aec.SampleRate
	// (16000, lihat session.go NewDuplexStream) -- TANPA resample di sini,
	// PCM 44.1kHz diputar oleh device 16kHz seolah rate-nya sama: audio
	// terdengar ~2.76x lebih lambat & pitch turun drastis ("suara monster",
	// bug nyata yg ditemukan lewat uji coba mic+speaker sungguhan, bukan
	// asumsi). Resample WAJIB di sini (bukan di Speaker/device.go) krn
	// deps.TTS.SampleRate() adalah properti TTS engine, bukan pipeline
	// audio umum.
	//
	// PAKAI ResampleHQ (BUKAN ResampleLinear) -- ini audio yg akan DIDENGAR
	// manusia (playback speaker), beda dari ResampleLinear yg dipakai jalur
	// STT/AEC (feature extraction, sudah tervalidasi exact-match numerik,
	// jangan disentuh). Interpolasi linear murni saat downsample 44100->16000
	// terbukti menghasilkan distorsi "muffled/underwater" (bug nyata kedua
	// yg ditemukan setelah fix sample-rate pertama, lewat uji coba mic+
	// speaker sungguhan) -- lihat komentar lengkap ResampleHQ di wav/resample.go.
	if srcRate := deps.TTS.SampleRate(); srcRate != aec.SampleRate {
		pcmReply = wav.ResampleHQ(pcmReply, srcRate, aec.SampleRate)
	}
	onLog("[%s] giliran selesai (total %.2fs)", time.Now().Format(timeStampFmt), time.Since(turnStart).Seconds())
	return transcript, reply, pcmReply, nil
}
