package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	ort "github.com/yalue/onnxruntime_go"

	"go-voice/aec"
	"go-voice/llmhook"
	"go-voice/resolve"
	"go-voice/stt"
	"go-voice/talkmode"
	"go-voice/tts"
	"go-voice/vad"
)

// newTalkCmd: `go-voice talk` — mode percakapan full-duplex, command UTAMA
// go-voice (mic+speaker real-time, AEC neural, barge-in). LLM opsional:
// tanpa endpoint terisi (flag/env/settings/.env QWEN_PROXY_URL, lihat
// resolveTalkLLM) tetap mode echo, transkrip diucapkan ulang TANPA LLM —
// fallback aman, tidak pernah error krn LLM tidak dikonfigurasi.
func newTalkCmd() *cobra.Command {
	var dtlnDir, whisperModelDir, whisperTokenizerDir, ttsModelDir, vadDir, libPath string
	var voiceID, lang string
	var seed int64
	var duckGain float32
	var llmEndpoint, llmAPIKey, llmModel string

	cmd := &cobra.Command{
		Use:           "talk",
		Short:         "Mode percakapan full-duplex (mic+speaker real-time)",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runTalk(talkOptions{
				dtlnDir:             dtlnDir,
				whisperModelDir:     whisperModelDir,
				whisperTokenizerDir: whisperTokenizerDir,
				ttsModelDir:         ttsModelDir,
				vadDir:              vadDir,
				libPath:             libPath,
				voiceID:             voiceID,
				lang:                lang,
				seed:                seed,
				duckGain:            duckGain,
				llmEndpoint:         llmEndpoint,
				llmAPIKey:           llmAPIKey,
				llmModel:            llmModel,
			})
		},
	}
	cmd.Flags().StringVar(&dtlnDir, "dtln-dir", "", "folder model DTLN-aec ONNX (default: resolve otomatis)")
	cmd.Flags().StringVar(&whisperModelDir, "whisper-model-dir", "", "folder model Whisper (default: resolve otomatis)")
	cmd.Flags().StringVar(&whisperTokenizerDir, "whisper-tokenizer-dir", "", "folder tokenizer Whisper (default: resolve otomatis)")
	cmd.Flags().StringVar(&ttsModelDir, "tts-model-dir", "", "folder model TTS Supertonic (default: resolve otomatis)")
	cmd.Flags().StringVar(&vadDir, "vad-dir", "", "folder model Silero VAD (default: resolve otomatis)")
	cmd.Flags().StringVar(&libPath, "lib", "", "path libonnxruntime (default: resolve otomatis)")
	cmd.Flags().StringVar(&voiceID, "voice", "M1", "voice id TTS (lihat voice_styles/ model)")
	cmd.Flags().StringVar(&lang, "lang", "id", "bahasa: id, en")
	cmd.Flags().Int64Var(&seed, "seed", 42, "seed RNG TTS (deterministik)")
	cmd.Flags().Float32Var(&duckGain, "duck-gain", talkmode.DefaultDuckGain, "skala playback saat AI bicara (barge-in aktif)")
	cmd.Flags().StringVar(&llmEndpoint, "llm-endpoint", "", "URL base LLM proxy OpenAI-compatible (default: settings.json atau env QWEN_PROXY_URL; kosong semua = mode echo)")
	cmd.Flags().StringVar(&llmAPIKey, "llm-api-key", "", "API key LLM proxy (default: env QWEN_PROXY_API_KEY / CLAUDE_PROXY_API_KEY)")
	cmd.Flags().StringVar(&llmModel, "llm-model", "", "model id LLM (default: qwen3.7-plus)")
	return cmd
}

type talkOptions struct {
	dtlnDir, whisperModelDir, whisperTokenizerDir, ttsModelDir, vadDir, libPath string
	voiceID, lang                                                               string
	seed                                                                        int64
	duckGain                                                                    float32
	llmEndpoint, llmAPIKey, llmModel                                            string
}

func runTalk(opts talkOptions) error {
	settings, _, err := loadSettings()
	if err != nil {
		return err
	}

	libPath, err := resolveTalkLib(opts.libPath, &settings)
	if err != nil {
		return err
	}
	ort.SetSharedLibraryPath(libPath)
	if err := ort.InitializeEnvironment(); err != nil {
		return fmt.Errorf("gagal init ONNX Runtime (lib=%s): %w", libPath, err)
	}
	defer ort.DestroyEnvironment()

	dtlnDir, err := resolveTalkDTLN(opts.dtlnDir, &settings)
	if err != nil {
		return err
	}
	echoCanceller, err := aec.New(dtlnDir)
	if err != nil {
		return fmt.Errorf("gagal memuat AEC: %w", err)
	}
	defer echoCanceller.Destroy()

	vadDir, err := resolveTalkVAD(opts.vadDir, &settings)
	if err != nil {
		return err
	}
	vadModelPath := vadDir + "/silero_vad.onnx"
	vadDetector, err := vad.New(vadModelPath)
	if err != nil {
		return fmt.Errorf("gagal memuat VAD: %w", err)
	}
	defer vadDetector.Destroy()
	bargeIn, err := vad.NewBargeInDetector(vadModelPath)
	if err != nil {
		return fmt.Errorf("gagal memuat BargeInDetector: %w", err)
	}
	defer bargeIn.Destroy()

	whisperModelDir, whisperTokenizerDir, err := resolveTalkWhisper(opts, &settings)
	if err != nil {
		return err
	}
	sttEngine, err := stt.NewEngine(whisperModelDir, whisperTokenizerDir)
	if err != nil {
		return fmt.Errorf("gagal memuat engine STT: %w", err)
	}
	defer sttEngine.Destroy()

	ttsModelDir, err := resolveTalkTTS(opts.ttsModelDir, &settings)
	if err != nil {
		return err
	}
	ttsEngine, err := tts.NewEngine(ttsModelDir + "/onnx")
	if err != nil {
		return fmt.Errorf("gagal memuat engine TTS: %w", err)
	}
	defer ttsEngine.Destroy()

	voice, err := tts.LoadVoice(ttsModelDir + "/voice_styles/" + opts.voiceID + ".json")
	if err != nil {
		return fmt.Errorf("gagal memuat voice %s: %w", opts.voiceID, err)
	}
	defer voice.Destroy()

	llmHook, llmModel := resolveTalkLLM(opts, &settings)

	session, err := talkmode.NewSession(talkmode.SessionConfig{
		AEC:      echoCanceller,
		VAD:      vadDetector,
		BargeIn:  bargeIn,
		DuckGain: opts.duckGain,
		Turn: talkmode.TurnDeps{
			STT:   sttEngine,
			TTS:   ttsEngine,
			Voice: voice,
			Lang:  opts.lang,
			Seed:  opts.seed,
			LLM:   llmHook, // nil = mode echo (fallback aman, lihat resolveTalkLLM)
		},
		OnLog: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format+"\n", args...)
		},
	})
	if err != nil {
		return fmt.Errorf("gagal menyiapkan Session: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := session.Start(ctx); err != nil {
		return fmt.Errorf("gagal memulai Session: %w", err)
	}
	defer session.Stop()

	if llmHook != nil {
		printSuccess("go-voice talk aktif — mic+speaker real-time (LLM aktif: %s). Ctrl+C utk keluar.", llmModel)
	} else {
		printSuccess("go-voice talk aktif — mic+speaker real-time (mode echo, tanpa LLM). Ctrl+C utk keluar.")
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sig:
		fmt.Fprintln(os.Stderr, "\nmenutup sesi...")
	case <-ctx.Done():
	}
	return nil
}

func resolveTalkLib(flag string, settings *Settings) (string, error) {
	spec := resolve.LibSpec{
		Explicit: firstNonEmpty(flag, envOr("ONNXRUNTIME_LIB", "")),
		URL:      settings.LibURL,
		SHA256:   settings.LibSHA256,
		CacheDir: settings.CacheDir,
	}
	path, hash, err := resolve.EnsureLib(spec)
	if err != nil {
		return "", err
	}
	if hash != "" {
		settings.LibSHA256 = hash
		saveSettings(*settings) //nolint: hash trust-on-first; abaikan error tulis
	}
	return path, nil
}

func resolveTalkDTLN(flag string, settings *Settings) (string, error) {
	spec := resolve.DTLNSpec{
		Explicit: flag,
		URLBase:  settings.DTLNURLBase,
		Hashes:   settings.DTLNHashes,
		CacheDir: settings.CacheDir,
	}
	dir, hashes, err := resolve.EnsureDTLN(spec)
	if err != nil {
		return "", fmt.Errorf("resolve DTLN: %w (lihat tts-go/spike/aec-poc/cmd/dtln-probe/README.md cara generate model)", err)
	}
	if len(hashes) > 0 {
		if settings.DTLNHashes == nil {
			settings.DTLNHashes = map[string]string{}
		}
		for k, v := range hashes {
			settings.DTLNHashes[k] = v
		}
		saveSettings(*settings)
	}
	return dir, nil
}

func resolveTalkVAD(flag string, settings *Settings) (string, error) {
	spec := resolve.VADSpec{
		Explicit: flag,
		URL:      settings.VADURL,
		SHA256:   settings.VADSHA256,
		CacheDir: settings.CacheDir,
	}
	dir, hashes, err := resolve.EnsureVAD(spec)
	if err != nil {
		return "", fmt.Errorf("resolve VAD: %w", err)
	}
	if h, ok := hashes["silero_vad.onnx"]; ok {
		settings.VADSHA256 = h
		saveSettings(*settings)
	}
	return dir, nil
}

func resolveTalkWhisper(opts talkOptions, settings *Settings) (modelDir, tokenizerDir string, err error) {
	spec := resolve.WhisperSpec{
		ModelExplicit:     opts.whisperModelDir,
		ModelURLBase:      settings.WhisperModelURLBase,
		ModelHashes:       settings.WhisperModelHashes,
		TokenizerExplicit: opts.whisperTokenizerDir,
		TokenizerURLBase:  settings.WhisperTokenizerURLBase,
		TokenizerHashes:   settings.WhisperTokenizerHashes,
		CacheDir:          settings.CacheDir,
	}
	sp := startSpinner("mengunduh/memuat model Whisper (~825MB, sekali saja)...")
	modelDir, modelHashes, err := resolve.EnsureWhisperModel(spec)
	if err != nil {
		sp.finish()
		return "", "", fmt.Errorf("resolve model Whisper: %w", err)
	}
	if len(modelHashes) > 0 {
		if settings.WhisperModelHashes == nil {
			settings.WhisperModelHashes = map[string]string{}
		}
		for k, v := range modelHashes {
			settings.WhisperModelHashes[k] = v
		}
		saveSettings(*settings)
	}
	tokenizerDir, tokHashes, err := resolve.EnsureWhisperTokenizer(spec)
	if err != nil {
		sp.finish()
		return "", "", fmt.Errorf("resolve tokenizer Whisper: %w", err)
	}
	if len(tokHashes) > 0 {
		if settings.WhisperTokenizerHashes == nil {
			settings.WhisperTokenizerHashes = map[string]string{}
		}
		for k, v := range tokHashes {
			settings.WhisperTokenizerHashes[k] = v
		}
		saveSettings(*settings)
	}
	sp.succeed(dim("model Whisper dimuat"))
	return modelDir, tokenizerDir, nil
}

func resolveTalkTTS(flag string, settings *Settings) (string, error) {
	spec := resolve.TTSSpec{
		Explicit: flag,
		URL:      settings.TTSURL,
		SHA256:   settings.TTSSHA256,
		CacheDir: settings.CacheDir,
	}
	sp := startSpinner("mengunduh/memuat model TTS Supertonic (~369MB, sekali saja)...")
	dir, hash, err := resolve.EnsureTTSModel(spec)
	if err != nil {
		sp.finish()
		return "", fmt.Errorf("resolve model TTS: %w", err)
	}
	if hash != "" {
		settings.TTSSHA256 = hash
		saveSettings(*settings)
	}
	sp.succeed(dim("model TTS dimuat"))
	return dir, nil
}

// defaultLLMModel: model id default kalau --llm-model/GOVOICE_LLM_MODEL
// tidak diisi — dikonfirmasi LANGSUNG hidup di endpoint QWEN_PROXY (bukan
// asumsi dari dokumentasi), bukan hardcode permanen (overridable via flag).
const defaultLLMModel = "qwen3.7-plus"

// resolveTalkLLM meresolusi llmhook.Hook dari precedence flag > env >
// settings.json > env QWEN_PROXY_URL (default proxy, sesuai keputusan
// desain — user sudah taruh credential-nya di .env root repo, lihat
// dotenv.go's loadDotEnv yg dipanggil di main() sebelum ini). Endpoint
// kosong di SEMUA sumber = mode echo (llmHook nil), BUKAN error — LLM
// selalu opsional, talk-mode tetap berguna tanpa LLM (verifikasi
// AEC+VAD+STT+TTS).
//
// TIDAK PERNAH menulis balik ke settings.json (BEDA dari resolver aset lain
// spt resolveTalkDTLN/resolveTalkTTS yg memang WAJIB persist hash trust-
// on-first-download) — bug nyata yg diperbaiki: versi lama auto-persist
// endpoint di sini tiap kali beda dari settings.LLMEndpoint, TANPA
// menyentuh API key (sengaja tidak dipersist, lihat komentar
// Settings.LLMEndpoint di config.go). Efeknya: sekali user coba
// --llm-endpoint proxy lain (mis. uji CLAUDE_PROXY), endpoint itu
// "nyangkut" permanen di settings.json, TAPI run berikutnya tanpa flag
// eksplisit tetap fallback API key ke QWEN_PROXY_API_KEY (env pertama di
// urutan precedence apiKey) — kombinasi endpoint-A + apiKey-B mismatch,
// HTTP 401, TANPA sinyal apa pun bahwa penyebabnya endpoint "nyangkut" dari
// sesi sebelumnya. Field settings.LLMEndpoint SEKARANG cuma dibaca (bukan
// ditulis) di sini — endpoint permanen HARUS via `go-voice set-url` kalau
// nanti ditambahkan (BELUM ada subcommand-nya, lihat commands.go), BUKAN
// efek samping menjalankan `talk`. Konsisten dgn field settings lain
// (dtlnUrlBase dkk cuma berubah via set-url eksplisit).
func resolveTalkLLM(opts talkOptions, settings *Settings) (hook llmhook.Hook, model string) {
	endpoint := firstNonEmpty(
		opts.llmEndpoint,
		envOr("GOVOICE_LLM_ENDPOINT", ""),
		settings.LLMEndpoint,
		envOr("QWEN_PROXY_URL", ""),
	)
	if endpoint == "" {
		return nil, ""
	}
	apiKey := firstNonEmpty(
		opts.llmAPIKey,
		envOr("GOVOICE_LLM_API_KEY", ""),
		envOr("QWEN_PROXY_API_KEY", ""),
		envOr("CLAUDE_PROXY_API_KEY", ""),
	)
	model = firstNonEmpty(opts.llmModel, envOr("GOVOICE_LLM_MODEL", ""), defaultLLMModel)

	return llmhook.NewOpenAIHook(llmhook.OpenAIConfig{
		BaseURL: endpoint,
		APIKey:  apiKey,
		Model:   model,
	}), model
}
