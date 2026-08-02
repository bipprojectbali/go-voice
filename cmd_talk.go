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
	"go-voice/resolve"
	"go-voice/stt"
	"go-voice/talkmode"
	"go-voice/tts"
	"go-voice/vad"
)

// newTalkCmd: `go-voice talk` — mode percakapan full-duplex, command UTAMA
// go-voice (mic+speaker real-time, AEC neural, barge-in). Tanpa
// --llm-endpoint (belum diimplementasikan di v1 — lihat llmhook/hook.go):
// mode echo, transkrip diucapkan ulang TANPA LLM — cukup utk verifikasi
// AEC+VAD+STT+TTS bisa jalan bersamaan tanpa loop, tanpa bergantung proxy
// eksternal.
func newTalkCmd() *cobra.Command {
	var dtlnDir, whisperModelDir, whisperTokenizerDir, ttsModelDir, vadDir, libPath string
	var voiceID, lang string
	var seed int64
	var duckGain float32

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
	return cmd
}

type talkOptions struct {
	dtlnDir, whisperModelDir, whisperTokenizerDir, ttsModelDir, vadDir, libPath string
	voiceID, lang                                                               string
	seed                                                                        int64
	duckGain                                                                    float32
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
			LLM:   nil, // mode echo v1 (lihat komentar newTalkCmd)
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

	printSuccess("go-voice talk aktif — mic+speaker real-time (mode echo, tanpa LLM). Ctrl+C utk keluar.")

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
