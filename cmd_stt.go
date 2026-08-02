package main

import (
	"fmt"

	"github.com/spf13/cobra"

	ort "github.com/yalue/onnxruntime_go"

	"go-voice/resolve"
	"go-voice/stt"
	"go-voice/wav"
)

// newSTTCmd: `go-voice stt <file.wav>` — transkripsi batch (debug/testing),
// reuse engine yang sama nanti dipakai talk-mode (M4). Bukan mode utama
// go-voice (itu `talk`), tapi berguna utk verifikasi engine terpisah dari
// kompleksitas full-duplex.
func newSTTCmd() *cobra.Command {
	var modelDir, tokenizerDir, libPath string
	var maxTokens int

	cmd := &cobra.Command{
		Use:           "stt <file.wav>",
		Short:         "Transkripsi file audio jadi teks (batch, debug/testing)",
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, args []string) error {
			return runSTT(args[0], modelDir, tokenizerDir, libPath, maxTokens)
		},
	}
	cmd.Flags().StringVar(&modelDir, "model-dir", "", "folder model Whisper (default: resolve otomatis)")
	cmd.Flags().StringVar(&tokenizerDir, "tokenizer-dir", "", "folder tokenizer Whisper (default: resolve otomatis)")
	cmd.Flags().StringVar(&libPath, "lib", "", "path libonnxruntime (default: resolve otomatis)")
	cmd.Flags().IntVar(&maxTokens, "max-tokens", 128, "batas token digenerate")
	return cmd
}

func runSTT(audioPath, modelDirFlag, tokenizerDirFlag, libFlag string, maxTokens int) error {
	settings, _, err := loadSettings()
	if err != nil {
		return err
	}

	lSpec := resolve.LibSpec{
		Explicit: firstNonEmpty(libFlag, envOr("ONNXRUNTIME_LIB", "")),
		URL:      settings.LibURL,
		SHA256:   settings.LibSHA256,
		CacheDir: settings.CacheDir,
	}
	libPath, libHash, err := resolve.EnsureLib(lSpec)
	if err != nil {
		return err
	}
	if libHash != "" {
		settings.LibSHA256 = libHash
		saveSettings(settings) //nolint: hash trust-on-first; abaikan error tulis
	}

	wSpec := resolve.WhisperSpec{
		ModelExplicit:     modelDirFlag,
		ModelURLBase:      settings.WhisperModelURLBase,
		ModelHashes:       settings.WhisperModelHashes,
		TokenizerExplicit: tokenizerDirFlag,
		TokenizerURLBase:  settings.WhisperTokenizerURLBase,
		TokenizerHashes:   settings.WhisperTokenizerHashes,
		CacheDir:          settings.CacheDir,
	}
	sp := startSpinner("mengunduh/memuat model Whisper (~825MB, sekali saja)...")
	modelDir, modelHashes, err := resolve.EnsureWhisperModel(wSpec)
	if err != nil {
		sp.finish()
		return fmt.Errorf("resolve model Whisper: %w", err)
	}
	if len(modelHashes) > 0 {
		if settings.WhisperModelHashes == nil {
			settings.WhisperModelHashes = map[string]string{}
		}
		for k, v := range modelHashes {
			settings.WhisperModelHashes[k] = v
		}
		saveSettings(settings)
	}
	tokenizerDir, tokHashes, err := resolve.EnsureWhisperTokenizer(wSpec)
	if err != nil {
		sp.finish()
		return fmt.Errorf("resolve tokenizer Whisper: %w", err)
	}
	if len(tokHashes) > 0 {
		if settings.WhisperTokenizerHashes == nil {
			settings.WhisperTokenizerHashes = map[string]string{}
		}
		for k, v := range tokHashes {
			settings.WhisperTokenizerHashes[k] = v
		}
		saveSettings(settings)
	}
	sp.succeed(dim("model Whisper dimuat"))

	ort.SetSharedLibraryPath(libPath)
	if err := ort.InitializeEnvironment(); err != nil {
		return fmt.Errorf("gagal init ONNX Runtime (lib=%s): %w", libPath, err)
	}
	defer ort.DestroyEnvironment()

	engine, err := stt.NewEngine(modelDir, tokenizerDir)
	if err != nil {
		return fmt.Errorf("gagal memuat engine STT: %w", err)
	}
	defer engine.Destroy()

	raw, srcRate, err := wav.ReadMonoS16(audioPath)
	if err != nil {
		return fmt.Errorf("baca %s: %w", audioPath, err)
	}
	audio := wav.ResampleLinear(wav.S16ToF32(raw), srcRate, stt.SampleRate)

	sp2 := startSpinner("mentranskripsi...")
	text, err := engine.Transcribe(audio, stt.TranscribeOptions{MaxNewTokens: maxTokens})
	if err != nil {
		sp2.finish()
		return fmt.Errorf("transkripsi gagal: %w", err)
	}
	sp2.succeed("transkripsi selesai")

	fmt.Println(text)
	return nil
}
