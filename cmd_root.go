package main

import (
	"github.com/spf13/cobra"
)

// newRootCmd membangun command root 'go-voice' + subcommand config/set-url/set.
// Beda dari tts-go: root TIDAK punya RunE default (tts-go adalah CLI
// single-purpose "tts <teks>"), go-voice adalah router noun-first ("go-voice
// talk", "go-voice stt <file>", "go-voice tts <teks>") krn menggabungkan
// beberapa mode operasi berbeda dalam satu binary.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "go-voice",
		Short:         "go-voice — STT+TTS full-duplex (single binary)",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.SetVersionTemplate("go-voice {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = false

	root.AddCommand(newConfigCmd(), newSetURLCmd(), newSetCmd(), newSTTCmd(), newTalkCmd())
	return root
}
