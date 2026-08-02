package stt

import (
	"fmt"

	ort "github.com/yalue/onnxruntime_go"
)

// TranscribeOptions: parameter satu panggilan Transcribe.
type TranscribeOptions struct {
	// MaxNewTokens: batas token yg di-generate (safety cap thd decoder yg
	// TIDAK PUNYA KV-cache — tiap step re-run seluruh sequence, O(n^2). Untuk
	// balasan percakapan pendek (talk-mode), bukan transkripsi paragraf
	// panjang, nilai kecil (mis. 128) sudah cukup.
	MaxNewTokens int
}

// DefaultTranscribeOptions: nilai wajar utk talk-mode (ucapan pendek).
func DefaultTranscribeOptions() TranscribeOptions {
	return TranscribeOptions{MaxNewTokens: 128}
}

// Transcribe mengubah audio float32 [-1,1] mono @16kHz jadi teks Indonesia.
// audio otomatis di-pad/dipotong ke ChunkSamples (30 detik) — v1 TIDAK
// menangani sliding-window utk audio >30 detik (lihat chunk.go).
func (e *Engine) Transcribe(audio []float32, opts TranscribeOptions) (string, error) {
	padded := PadOrTrimAudio(audio)
	melData, nFrames := LogMelSpectrogram(padded, e.filters)
	if nFrames != 3000 {
		// PadOrTrimAudio menjamin ChunkSamples persis, tapi ditegaskan di sini
		// krn encoder ONNX modelnya statik expect exactly 3000 frame (30s).
		return "", fmt.Errorf("stt: nFrames=%d, model wajib 3000 (audio harus persis 30s setelah pad/trim)", nFrames)
	}

	melF32 := make([]float32, len(melData))
	for i, v := range melData {
		melF32[i] = float32(v)
	}

	inputFeatures, err := ort.NewTensor(ort.NewShape(1, NMels, int64(nFrames)), melF32)
	if err != nil {
		return "", fmt.Errorf("buat tensor input_features: %w", err)
	}
	defer inputFeatures.Destroy()

	encOut := []ort.Value{nil}
	if err := e.encoder.Run([]ort.Value{inputFeatures}, encOut); err != nil {
		return "", fmt.Errorf("encoder run: %w", err)
	}
	encoderHidden := encOut[0].(*ort.Tensor[float32])
	defer encoderHidden.Destroy()

	// SOT sequence: [startoftranscript, <|id|>, transcribe, notimestamps] —
	// dikonfirmasi dari added_tokens.json model asli (lihat engine.go const).
	tokens := []int64{TokenStartOfTranscript, TokenIndonesian, TokenTranscribe, TokenNoTimestamps}

	maxNew := opts.MaxNewTokens
	if maxNew <= 0 {
		maxNew = DefaultTranscribeOptions().MaxNewTokens
	}

	for step := 0; step < maxNew; step++ {
		next, err := e.decodeStep(tokens, encoderHidden)
		if err != nil {
			return "", fmt.Errorf("decode step %d: %w", step, err)
		}
		if next == TokenEOS {
			break
		}
		tokens = append(tokens, next)
	}

	// Buang SOT sequence dari hasil sebelum di-decode ke teks — cuma token
	// yg BENAR-BENAR di-generate model yg relevan sbg transkrip.
	generated := tokens[4:]
	genInt := make([]int, len(generated))
	for i, t := range generated {
		genInt[i] = int(t)
	}
	return e.tok.Decode(genInt, nil), nil
}

// decodeStep: SATU forward-pass decoder TANPA KV-cache (sesuai temuan
// riset: config.json & generation_config.json model ini eksplisit
// "use_cache": false, dan example.py resminya melakukan pola yg sama —
// seluruh `tokens` yg sudah tumbuh dikirim ulang tiap step, bukan cuma
// token terakhir + past state). Trade-off O(n^2) diterima utk balasan
// percakapan pendek (lihat TranscribeOptions.MaxNewTokens).
func (e *Engine) decodeStep(tokens []int64, encoderHidden *ort.Tensor[float32]) (int64, error) {
	inputIDs, err := ort.NewTensor(ort.NewShape(1, int64(len(tokens))), append([]int64(nil), tokens...))
	if err != nil {
		return 0, err
	}
	defer inputIDs.Destroy()

	out := []ort.Value{nil}
	if err := e.decoder.Run([]ort.Value{inputIDs, encoderHidden}, out); err != nil {
		return 0, err
	}
	logits := out[0].(*ort.Tensor[float32])
	defer logits.Destroy()

	// logits shape [1, seq_len, vocab_size] — ambil step TERAKHIR (posisi
	// seq_len-1), argmax utk greedy decoding.
	data := logits.GetData()
	shape := logits.GetShape()
	vocabSize := int(shape[2])
	seqLen := int(shape[1])
	lastStepOffset := (seqLen - 1) * vocabSize

	bestID := 0
	bestVal := data[lastStepOffset]
	for v := 1; v < vocabSize; v++ {
		val := data[lastStepOffset+v]
		if val > bestVal {
			bestVal = val
			bestID = v
		}
	}
	return int64(bestID), nil
}
