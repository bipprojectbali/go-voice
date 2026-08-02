// Command aec-smoke adalah smoke-test manual untuk audioio+aec — regenerasi
// dari tts-go/spike/aec-poc/cmd/dtln-live/main.go, tapi memakai package
// reusable (audioio.NewDuplexStream + aec.AEC) alih-alih kode sekali-pakai.
//
// Tujuan M1 (lihat plan): verifikasi bahwa hasil copy aec/ + audioio/ baru
// masih memberi reduksi echo yang konsisten dgn baseline spike (-31dB live).
//
// SPIKE/DEBUG TOOL — bukan bagian talk-mode produksi. Jalankan langsung di
// terminal (butuh mic & speaker sungguhan, bukan lewat automation).
package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"time"

	ort "github.com/yalue/onnxruntime_go"

	"go-voice/aec"
	"go-voice/audioio"
	"go-voice/wav"
)

func main() {
	inputPath := flag.String("input", "", "wajib: file WAV yang diputar via speaker sbg far-end (mis. output tts-go)")
	outputPath := flag.String("output", "aec-smoke-clean.wav", "file WAV hasil mic SETELAH AEC")
	rawOutputPath := flag.String("raw-output", "aec-smoke-raw.wav", "file WAV hasil mic SEBELUM AEC (utk perbandingan A/B)")
	seconds := flag.Int("seconds", 15, "durasi rekaman (detik) - safety cap")
	loop := flag.Bool("loop", false, "ulang -input terus-menerus mengisi -seconds — pakai ini utk uji double-talk")
	libPath := flag.String("lib", "", "path libonnxruntime.dylib (default: cache OS ~/Library/Caches/go-voice/lib)")
	onnxDir := flag.String("onnx-dir", ".", "folder berisi dtln_aec_256_{1,2}.onnx")
	flag.Parse()

	if *inputPath == "" {
		log.Fatal("wajib: -input <file.wav> (audio yg diputar lewat speaker sbg far-end)")
	}

	lib := *libPath
	if lib == "" {
		lib = defaultLibPath()
	}
	ort.SetSharedLibraryPath(lib)
	if err := ort.InitializeEnvironment(); err != nil {
		log.Fatalf("InitializeEnvironment: %v (pastikan libonnxruntime ada di %s, atau set -lib)", err, lib)
	}
	defer ort.DestroyEnvironment()

	echoCanceller, err := aec.New(*onnxDir)
	if err != nil {
		log.Fatalf("aec.New: %v (model dtln_aec_256_{1,2}.onnx belum ada di %s — lihat tts-go/spike/aec-poc/cmd/dtln-probe/README.md cara generate)", err, *onnxDir)
	}
	defer echoCanceller.Destroy()

	farendRaw, srcRate, err := wav.ReadMonoS16(*inputPath)
	if err != nil {
		log.Fatalf("baca -input: %v", err)
	}
	farendOnceF32 := wav.ResampleLinear(wav.S16ToF32(farendRaw), srcRate, aec.SampleRate)

	totalNeeded := aec.SampleRate * (*seconds)
	var farend []float32
	if *loop {
		for len(farend) < totalNeeded {
			farend = append(farend, farendOnceF32...)
		}
		farend = farend[:totalNeeded]
	} else {
		farend = append(farendOnceF32, make([]float32, totalNeeded)...)
	}
	var farendPos int

	var cleaned, rawCapture []float32
	var hopCount int
	var lastReport time.Time

	stream, err := audioio.NewDuplexStream(audioio.DuplexConfig{
		SampleRate: aec.SampleRate,
		HopSize:    aec.BlockShift,
		LogFunc:    audioio.StderrLogger,
		OnHop: func(mic, far []float32) {
			rawCapture = append(rawCapture, mic...)
			out, err := echoCanceller.Process(mic, far)
			if err != nil {
				log.Println("aec.Process:", err)
				return
			}
			cleaned = append(cleaned, out...)
			hopCount++
			if time.Since(lastReport) >= time.Second {
				lastReport = time.Now()
				elapsed := float64(hopCount*aec.BlockShift) / float64(aec.SampleRate)
				fmt.Fprintf(os.Stderr, "[%5.1fs] hop=%d\n", elapsed, hopCount)
			}
		},
	}, func(n int) []float32 {
		chunk := make([]float32, n)
		for i := 0; i < n; i++ {
			if farendPos < len(farend) {
				chunk[i] = farend[farendPos]
				farendPos++
			}
		}
		return chunk
	})
	if err != nil {
		log.Fatalf("NewDuplexStream: %v", err)
	}
	defer stream.Close()

	mode := "SEKALI lalu silence"
	if *loop {
		mode = "LOOP terus-menerus (double-talk)"
	}
	fmt.Fprintf(os.Stderr, "aec-smoke — memutar %q (%s) & merekam mic bersamaan (%ds), AEC=DTLN-via-ONNX...\n",
		*inputPath, mode, *seconds)
	if *loop {
		fmt.Fprintln(os.Stderr, "Bicara ke mic SEKARANG SAMBIL TTS masih bunyi, ini uji double-talk.")
	}

	if err := stream.Start(); err != nil {
		log.Fatalf("stream.Start: %v", err)
	}
	time.Sleep(time.Duration(*seconds) * time.Second)
	if err := stream.Stop(); err != nil {
		log.Fatalf("stream.Stop: %v", err)
	}

	if err := wav.WriteMonoS16(*outputPath, wav.F32ToS16(cleaned), aec.SampleRate); err != nil {
		log.Fatalf("tulis -output: %v", err)
	}
	fmt.Fprintf(os.Stderr, "Selesai → %s (%d hop, %.1fs)\n", *outputPath, hopCount,
		float64(len(cleaned))/float64(aec.SampleRate))

	if *rawOutputPath != "" {
		if err := wav.WriteMonoS16(*rawOutputPath, wav.F32ToS16(rawCapture), aec.SampleRate); err != nil {
			log.Fatalf("tulis -raw-output: %v", err)
		}
		fmt.Fprintf(os.Stderr, "Mic mentah (sebelum AEC, utk A/B) → %s\n", *rawOutputPath)
	}

	printReductionSummary(rawCapture, cleaned)
}

// printReductionSummary mencetak reduksi RMS keseluruhan — pembanding cepat
// terhadap baseline spike (-31dB live, lihat tts-go/spike/aec-poc/cmd/dtln-live/README.md).
func printReductionSummary(raw, clean []float32) {
	n := len(raw)
	if len(clean) < n {
		n = len(clean)
	}
	if n == 0 {
		return
	}
	rmsRaw := rms(raw[:n])
	rmsClean := rms(clean[:n])
	if rmsRaw < 1e-9 || rmsClean < 1e-9 {
		return
	}
	db := 20 * math.Log10(rmsClean/rmsRaw)
	fmt.Fprintf(os.Stderr, "Reduksi RMS keseluruhan: %.2f dB (bandingkan dgn baseline spike -31.16dB)\n", db)
}

func rms(s []float32) float64 {
	var sum float64
	for _, v := range s {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(s)))
}

func defaultLibPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	// Sesuai resolve/lib.go: cache go-voice sendiri, terpisah dari tts-go.
	return home + "/Library/Caches/go-voice/lib/libonnxruntime.1.26.0.dylib"
}
