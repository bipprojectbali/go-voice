// Command stt-poc adalah gerbang validasi WAJIB (lihat plan M2 sub-tahap A)
// sebelum stt/ dipercaya sbg produksi: transkripsi satu file WAV lewat
// stt.Engine, dibandingkan MANUAL oleh operator dengan output example.py
// resmi model (Python) pada file yang SAMA.
//
// SPIKE/DEBUG TOOL. Jalankan: ./stt-poc -audio rekaman.wav -model-dir
// <dir berisi config.json+encoder+decoder.onnx> -tokenizer-dir <dir berisi
// vocab.json+merges.txt+preprocessor_config.json>
package main

import (
	"flag"
	"log"
	"os"

	ort "github.com/yalue/onnxruntime_go"

	"go-voice/stt"
	"go-voice/wav"
)

func main() {
	audioPath := flag.String("audio", "", "wajib: file WAV (akan di-resample ke 16kHz mono bila perlu)")
	modelDir := flag.String("model-dir", ".", "folder berisi config.json + encoder/decoder .onnx")
	tokenizerDir := flag.String("tokenizer-dir", ".", "folder berisi vocab.json + merges.txt + preprocessor_config.json")
	libPath := flag.String("lib", "", "path libonnxruntime.dylib")
	maxTokens := flag.Int("max-tokens", 128, "batas token digenerate")
	flag.Parse()

	if *audioPath == "" {
		log.Fatal("wajib: -audio <file.wav>")
	}

	lib := *libPath
	if lib == "" {
		home, _ := os.UserHomeDir()
		lib = home + "/Library/Caches/go-voice/lib/libonnxruntime.1.26.0.dylib"
	}
	ort.SetSharedLibraryPath(lib)
	if err := ort.InitializeEnvironment(); err != nil {
		log.Fatalf("InitializeEnvironment: %v (pastikan libonnxruntime ada di %s, atau set -lib)", err, lib)
	}
	defer ort.DestroyEnvironment()

	raw, srcRate, err := wav.ReadMonoS16(*audioPath)
	if err != nil {
		log.Fatalf("baca -audio: %v", err)
	}
	audio := wav.ResampleLinear(wav.S16ToF32(raw), srcRate, stt.SampleRate)
	log.Printf("audio: %d sample @ %dHz asli -> %.2fs @ %dHz", len(raw), srcRate,
		float64(len(audio))/float64(stt.SampleRate), stt.SampleRate)

	engine, err := stt.NewEngine(*modelDir, *tokenizerDir)
	if err != nil {
		log.Fatalf("NewEngine: %v", err)
	}
	defer engine.Destroy()

	log.Println("menjalankan encoder+decoder...")
	text, err := engine.Transcribe(audio, stt.TranscribeOptions{MaxNewTokens: *maxTokens})
	if err != nil {
		log.Fatalf("Transcribe: %v", err)
	}

	log.Println("=== TRANSKRIP (Go) ===")
	log.Println(text)
	log.Println("=== bandingkan MANUAL dgn output example.py Python pada file yang SAMA ===")
}
