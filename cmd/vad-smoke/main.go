// Command vad-smoke memverifikasi package vad thd fixture Python secara
// manual (butuh ort.InitializeEnvironment, tidak bisa dijalankan dari `go
// test` murni tanpa environment ONNX aktif — beda dari test unit yg
// env-gated via GOVOICE_SILERO_VAD_ONNX tapi tetap butuh proses caller yg
// sudah InitializeEnvironment).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"

	ort "github.com/yalue/onnxruntime_go"

	"go-voice/vad"
)

type fixture struct {
	Chunks [][]float32 `json:"chunks"`
	Probs  []float32   `json:"probs"`
}

func main() {
	modelPath := flag.String("model", "", "wajib: path silero_vad.onnx")
	fixturePath := flag.String("fixture", "", "wajib: path silero_vad_fixture.json")
	libPath := flag.String("lib", "", "path libonnxruntime.dylib")
	flag.Parse()

	if *modelPath == "" || *fixturePath == "" {
		log.Fatal("wajib: -model <silero_vad.onnx> -fixture <silero_vad_fixture.json>")
	}

	lib := *libPath
	if lib == "" {
		home, _ := os.UserHomeDir()
		lib = home + "/Library/Caches/go-voice/lib/libonnxruntime.1.26.0.dylib"
	}
	ort.SetSharedLibraryPath(lib)
	if err := ort.InitializeEnvironment(); err != nil {
		log.Fatalf("InitializeEnvironment: %v", err)
	}
	defer ort.DestroyEnvironment()

	b, err := os.ReadFile(*fixturePath)
	if err != nil {
		log.Fatalf("baca fixture: %v", err)
	}
	var fx fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		log.Fatalf("parse fixture: %v", err)
	}

	det, err := vad.New(*modelPath)
	if err != nil {
		log.Fatalf("vad.New: %v", err)
	}
	defer det.Destroy()

	var maxDiff float64
	for i, chunk := range fx.Chunks {
		prob, err := det.Process(chunk)
		if err != nil {
			log.Fatalf("Process chunk %d: %v", i, err)
		}
		diff := math.Abs(float64(prob - fx.Probs[i]))
		if diff > maxDiff {
			maxDiff = diff
		}
		fmt.Printf("chunk %d: got=%.6f want=%.6f diff=%.6f\n", i, prob, fx.Probs[i], diff)
	}
	fmt.Printf("\nmax diff: %.6f\n", maxDiff)
	if maxDiff > 1e-4 {
		fmt.Println("GAGAL: diff melebihi toleransi 1e-4")
		os.Exit(1)
	}
	fmt.Println("OK: Detector.Process cocok dgn fixture Python")
}
