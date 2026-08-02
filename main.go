// go-voice: single-binary Go CLI untuk STT+TTS full-duplex (mic+speaker
// real-time, AEC neural via ONNX, barge-in). Repo terpisah dari tts-go
// (fondasi: engine TTS Supertonic) — go-voice tidak mengimpor tts-go,
// kode relevan (resolver, wav helper, dsb.) di-copy/adaptasi mandiri.
//
//	go-voice talk                      # mode percakapan full-duplex (v1 utama)
//	go-voice stt rekaman.wav           # transkripsi batch (debug/testing)
//	go-voice tts "teks"                # sintesis batch (debug/testing)
//	go-voice config                    # tampilkan konfigurasi efektif
package main

import (
	"os"
)

// version diisi saat build via -ldflags "-X main.version=...". Default "dev".
var version = "dev"

func main() {
	// Muat .env di cwd sebelum apa pun lain — cuma fallback opsional utk
	// credential proxy LLM (lihat dotenv.go), diam kalau file tidak ada.
	if err := loadDotEnv(".env"); err != nil {
		printError("%v", err)
		os.Exit(1)
	}
	if err := newRootCmd().Execute(); err != nil {
		printError("%v", err)
		os.Exit(1)
	}
}
