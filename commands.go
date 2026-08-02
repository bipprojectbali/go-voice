package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

// Subcommand konfigurasi Cobra: config, set-url, set. Pola sama dgn
// tts-go/commands.go, diperluas utk 4 aset (lib/dtln/whisper-model/
// whisper-tokenizer/vad) alih-alih hanya lib+model.

func newConfigCmd() *cobra.Command {
	return &cobra.Command{
		Use:           "config",
		Short:         "Tampilkan settings efektif + lokasinya",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runConfigShow()
		},
	}
}

func newSetURLCmd() *cobra.Command {
	var lib, dtln, whisperModel, whisperTokenizer, vad, ttsModel string
	cmd := &cobra.Command{
		Use:           "set-url",
		Short:         "Ubah URL unduh salah satu aset (hash di-reset → trust-on-first)",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			given := 0
			for _, v := range []string{lib, dtln, whisperModel, whisperTokenizer, vad, ttsModel} {
				if v != "" {
					given++
				}
			}
			if given != 1 {
				return fmt.Errorf("beri tepat satu: --lib, --dtln, --whisper-model, --whisper-tokenizer, --vad, atau --tts-model")
			}
			switch {
			case lib != "":
				return runSetURL("lib", lib)
			case dtln != "":
				return runSetURL("dtln", dtln)
			case whisperModel != "":
				return runSetURL("whisper-model", whisperModel)
			case whisperTokenizer != "":
				return runSetURL("whisper-tokenizer", whisperTokenizer)
			case vad != "":
				return runSetURL("vad", vad)
			default:
				return runSetURL("tts-model", ttsModel)
			}
		},
	}
	cmd.Flags().StringVar(&lib, "lib", "", "URL libonnxruntime")
	cmd.Flags().StringVar(&dtln, "dtln", "", "URL base folder model DTLN-aec ONNX")
	cmd.Flags().StringVar(&whisperModel, "whisper-model", "", "URL base folder model Whisper ONNX")
	cmd.Flags().StringVar(&whisperTokenizer, "whisper-tokenizer", "", "URL base folder tokenizer Whisper")
	cmd.Flags().StringVar(&vad, "vad", "", "URL model Silero VAD")
	cmd.Flags().StringVar(&ttsModel, "tts-model", "", "URL arsip model TTS Supertonic (tar.gz)")
	return cmd
}

func newSetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "set",
		Short:         "Ubah setting lain",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.AddCommand(&cobra.Command{
		Use:           "cache-dir <path>",
		Short:         "Ubah lokasi cache unduhan",
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, args []string) error {
			return runSetCacheDir(args[0])
		},
	})
	return cmd
}

// --- Aksi (dipisah dari wiring agar mudah dites) ---

func runConfigShow() error {
	s, _, err := loadSettings()
	if err != nil {
		return err
	}
	path, _ := settingsPath()
	fmt.Println(bold("Settings") + dim(" ("+path+")"))
	fmt.Printf("  %-24s %s\n", "libUrl", s.LibURL)
	fmt.Printf("  %-24s %s\n", "libSha256", shortHash(s.LibSHA256))
	fmt.Printf("  %-24s %s\n", "dtlnUrlBase", emptyOrDim(s.DTLNURLBase, "belum diset — lihat 'go-voice set-url --dtln <url>'"))
	fmt.Printf("  %-24s %s\n", "whisperModelUrlBase", s.WhisperModelURLBase)
	fmt.Printf("  %-24s %s\n", "whisperTokenizerUrlBase", s.WhisperTokenizerURLBase)
	fmt.Printf("  %-24s %s\n", "vadUrl", s.VADURL)
	fmt.Printf("  %-24s %s\n", "ttsUrl", s.TTSURL)
	fmt.Printf("  %-24s %s\n", "ttsSha256", shortHash(s.TTSSHA256))
	cache := s.CacheDir
	if cache == "" {
		cache = dim("(default cache dir OS)")
	}
	fmt.Printf("  %-24s %s\n", "cacheDir", cache)
	// API key TIDAK pernah ditampilkan di sini (dan tidak pernah dipersist
	// ke settings.json sama sekali — lihat komentar Settings.LLMEndpoint)
	// — hanya endpoint URL, bukan credential (Rule 7).
	fmt.Printf("  %-24s %s\n", "llmEndpoint", emptyOrDim(s.LLMEndpoint, "belum diset — lihat 'go-voice talk --llm-endpoint <url>' atau .env QWEN_PROXY_URL"))
	return nil
}

// runSetURL mengubah URL salah satu aset & mengosongkan hash terkait
// (trust-on-first-download). which: "lib"|"dtln"|"whisper-model"|
// "whisper-tokenizer"|"vad".
func runSetURL(which, url string) error {
	s, _, err := loadSettings()
	if err != nil {
		return err
	}
	switch which {
	case "lib":
		s.LibURL = url
		s.LibSHA256 = ""
	case "dtln":
		s.DTLNURLBase = url
		s.DTLNHashes = nil
	case "whisper-model":
		s.WhisperModelURLBase = url
		s.WhisperModelHashes = nil
	case "whisper-tokenizer":
		s.WhisperTokenizerURLBase = url
		s.WhisperTokenizerHashes = nil
	case "vad":
		s.VADURL = url
		s.VADSHA256 = ""
	case "tts-model":
		s.TTSURL = url
		s.TTSSHA256 = ""
	}
	if err := saveSettings(s); err != nil {
		return err
	}
	printSuccess("URL %s diset → %s", which, url)
	printHint("hash di-reset; akan diverifikasi & disimpan saat unduh berikutnya")
	return nil
}

func runSetCacheDir(path string) error {
	s, _, err := loadSettings()
	if err != nil {
		return err
	}
	s.CacheDir = path
	if err := saveSettings(s); err != nil {
		return err
	}
	printSuccess("cacheDir diset → %s", path)
	return nil
}

func shortHash(h string) string {
	if h == "" {
		return dim("(kosong — trust-on-first-download)")
	}
	if len(h) > 12 {
		return h[:12] + "…"
	}
	return h
}

// emptyOrDim menampilkan s, atau hint (di-dim) kalau s kosong. hint harus
// menyebut cara mengisi field yg BERSANGKUTAN — jangan pakai pesan generik
// yg menyebut command lain (bug lama: llmEndpoint sempat menyarankan
// 'set-url --dtln', yg tidak ada hubungannya).
func emptyOrDim(s, hint string) string {
	if s == "" {
		return dim("(" + hint + ")")
	}
	return s
}
