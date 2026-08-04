package talkmode

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go-voice/aec"
	"go-voice/llmhook"
	"go-voice/normalize"
	"go-voice/stt"
	"go-voice/tts"
	"go-voice/wav"
)

// ErrBackchannel: sentinel error dari RunTurn saat transkrip terdeteksi
// cuma kata pengisi (lihat isBackchannel) — dicek via errors.Is oleh
// pemanggil (session.go's processTurn) utk skip SISA giliran (TTS,
// Speaking, histori) tanpa dianggap kegagalan sungguhan. BUKAN error biasa
// (giliran ini "berhasil" dlm arti STT jalan normal, cuma sengaja tidak
// dilanjutkan) — dibedakan dari error STT/LLM/TTS lain yg memang gagal.
var ErrBackchannel = errors.New("talkmode: transkrip terdeteksi backchannel, giliran dilewati")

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

// backchannelWords: kata pengisi Indonesia+Inggris pendek yg TIDAK
// mencerminkan niat menyela sungguhan (mis. diucapkan reflektif sambil AI
// masih bicara panjang) -- port konsep dari riset pembanding voice-agent
// (miniVoxSetu's "B6 backchannel detection": kata spt "uh-huh"/"haan"/
// "accha" TIDAK memicu full interrupt). Daftar INI, BUKAN daftar final --
// diverifikasi cukup masuk akal utk bahasa Indonesia sehari-hari, TAPI
// belum diuji empiris (transkrip STT nyata blm dikumpulkan utk validasi
// daftar ini) -- WAJIB direvisi kalau uji nyata menunjukkan kata umum lain
// yg sering keliru dianggap giliran penuh, atau kata di sini ternyata
// justru sering jadi awal kalimat sungguhan (mis. "oh" diikuti pertanyaan).
var backchannelWords = map[string]bool{
	"hmm": true, "hm": true, "oh": true, "ah": true,
	"iya": true, "ya": true, "yaa": true, "oke": true, "ok": true,
	"eh": true, "em": true, "mm": true, "hah": true,
	"uh-huh": true, "mhm": true, "mmhm": true,
}

// isBackchannel: heuristik "giliran ini cuma kata pengisi, bukan niat
// bicara sungguhan" -- dicek SETELAH STT (baru tahu isi kata), SEBELUM
// panggil LLM (hindari boros satu round-trip LLM+TTS + balasan aneh thd
// kata pengisi, lihat RunTurn). CATATAN ARSITEKTUR PENTING: kalau giliran
// ini berasal dari barge-in (session.go's handleBargeIn), audio AI SUDAH
// TERLANJUR di-flush SEBELUM STT tahu isinya cuma backchannel -- trade-off
// SADAR demi latensi rendah (barge-in trigger dari RMS+Silero real-time,
// BUKAN nunggu STT, sama alasannya dgn riset pembanding telnyx-onset yg
// pilih VAD lokal drpd transcript-based krn "categorically faster"). Yang
// dicegah heuristik ini CUMA round-trip LLM+TTS percuma + balasan janggal,
// BUKAN mencegah audio AI sempat terpotong sesaat oleh kata pengisi.
//
// Heuristik: transkrip (setelah trim+lowercase+buang tanda baca ujung)
// SAMA PERSIS dgn satu kata di backchannelWords -- sengaja KONSERVATIF
// (bukan cocokkan substring/prefix, bukan cuma "kata pertama") supaya
// tidak salah membuang giliran sungguhan yg kebetulan diawali kata serupa
// (mis. "Oh iya, tolong ingatkan..." TETAP diproses penuh krn transkrip
// PENUHnya bukan cuma "oh").
func isBackchannel(transcript string) bool {
	t := strings.ToLower(strings.TrimSpace(transcript))
	t = strings.Trim(t, ".,!?;:")
	if t == "" {
		return true // STT kosong sepenuhnya -- tidak ada yg diucapkan
	}
	return backchannelWords[t]
}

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

	if isBackchannel(transcript) {
		// Kata pengisi/kosong -- lewati LLM+TTS sepenuhnya (hindari boros
		// round-trip + balasan janggal thd "hmm"/"oh"/dst, lihat komentar
		// isBackchannel). transcript TETAP dikembalikan (pemanggil boleh
		// log-nya), reply/pcmReply kosong -- pemanggil (session.go's
		// processTurn) WAJIB cek errors.Is(err, ErrBackchannel) & skip sisa
		// giliran, BUKAN treat ini sbg kegagalan.
		onLog("[%s] backchannel terdeteksi (%q) — giliran dilewati", time.Now().Format(timeStampFmt), transcript)
		return transcript, "", nil, ErrBackchannel
	}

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
