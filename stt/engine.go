package stt

import (
	"encoding/json"
	"fmt"
	"os"

	ort "github.com/yalue/onnxruntime_go"
)

// Token id spesial — dikonfirmasi via WebFetch langsung ke added_tokens.json
// model asli (cahya/whisper-medium-id), BUKAN diasumsikan dari dokumentasi
// generik Whisper. Lihat plan §temuan riset & stt/tokenizer_test.go fixture.
const (
	TokenEOS               = 50257 // <|endoftext|> — dipakai jg sbg EOS generation
	TokenStartOfTranscript = 50258
	TokenIndonesian        = 50275 // <|id|>
	TokenTranscribe        = 50359
	TokenNoTimestamps      = 50363
)

// modelConfig: subset field dari config.json yg dipakai runtime (bukan
// training-time seperti dropout dst).
type modelConfig struct {
	DecoderStartTokenID int `json:"decoder_start_token_id"`
	EOSTokenID          int `json:"eos_token_id"`
	MaxTargetPositions  int `json:"max_target_positions"`
}

// Engine memegang 2 sesi ONNX (encoder+decoder) + tokenizer + config.
// Pola sama dgn tts-go/synth.go's engine (reusable lintas panggilan
// Transcribe, satu goroutine pd satu waktu — ONNX session TIDAK dijamin
// goroutine-safe oleh onnxruntime_go).
type Engine struct {
	encoder *ort.DynamicAdvancedSession
	decoder *ort.DynamicAdvancedSession
	tok     *Tokenizer
	filters MelFilters
	cfg     modelConfig
}

// NewEngine memuat model dari modelDir (config.json + encoder/decoder .onnx)
// dan tokenizer dari tokenizerDir (vocab.json + merges.txt +
// preprocessor_config.json — preprocessor_config.json HARUS ada di
// tokenizerDir krn itu sumber mel_filters, lihat resolve/whisper.go).
func NewEngine(modelDir, tokenizerDir string) (*Engine, error) {
	cfgBytes, err := os.ReadFile(modelDir + "/config.json")
	if err != nil {
		return nil, fmt.Errorf("baca config.json: %w", err)
	}
	var cfg modelConfig
	if err := json.Unmarshal(cfgBytes, &cfg); err != nil {
		return nil, fmt.Errorf("parse config.json: %w", err)
	}

	tok, err := LoadTokenizer(tokenizerDir)
	if err != nil {
		return nil, fmt.Errorf("load tokenizer: %w", err)
	}
	filters, err := LoadMelFilters(tokenizerDir + "/preprocessor_config.json")
	if err != nil {
		return nil, fmt.Errorf("load mel filters: %w", err)
	}

	// IntraOpNumThreads=2: TANPA ini, default ONNX Runtime membuat thread
	// pool seukuran SELURUH core CPU fisik per session -- dgn 2 session DI
	// SINI (encoder+decoder, MASING-MASING dpt thread pool TERPISAH meski
	// SessionOptions yg sama di-pass ke keduanya -- dikonfirmasi lewat riset,
	// bukan asumsi: ONNX Runtime default `use_per_session_threads=true`,
	// jadi "threads=N" di sini berarti N*2 thread nyata utk STT saja) DAN 9
	// session ONNX lain aktif bersamaan di talk-mode (lihat komentar lebih
	// lengkap di aec/dtlnaec.go), thread oversubscription total bisa jauh
	// melebihi 8 core fisik mesin ini.
	//
	// RIWAYAT TUNING (jangan naikkan lagi tanpa uji nyata mic+speaker
	// SUNGGUHAN, bukan cuma microbenchmark headless): threads=4 SEMPAT
	// dicoba (benchmark headless 2 detik audio: threads=2->9.8s,
	// threads=4->5.5s, speedup nyata) TAPI terbukti merusak kualitas audio
	// playback saat diuji end-to-end nyata (suara "putus-putus"/distorsi
	// SEJAK giliran pertama) -- microbenchmark STT sendirian TIDAK menangkap
	// efek thread oversubscription thd hopWorker/Speaker yg berjalan
	// bersamaan. Diturunkan kembali ke 2 (nilai yg SUDAH terverifikasi jernih
	// end-to-end). Kesimpulan: speedup STT lewat threads lebih tinggi TIDAK
	// sepadan dgn resiko regresi kualitas audio -- kalau butuh STT lebih
	// cepat, akar sebenarnya adalah re-export model dgn KV-cache (di luar
	// scope perbaikan ini), BUKAN menaikkan threads lebih jauh.
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, fmt.Errorf("NewSessionOptions: %w", err)
	}
	defer opts.Destroy()
	if err := opts.SetIntraOpNumThreads(2); err != nil {
		return nil, fmt.Errorf("SetIntraOpNumThreads: %w", err)
	}
	// allow_spinning=0: TANPA ini thread pool busy-loop menyita CPU signifikan
	// bahkan saat idle (bug nyata: proses go-voice >200% CPU diam, laptop
	// panas) -- lihat komentar lebih lengkap di aec/dtlnaec.go.
	if err := opts.AddSessionConfigEntry("session.intra_op.allow_spinning", "0"); err != nil {
		return nil, fmt.Errorf("AddSessionConfigEntry allow_spinning: %w", err)
	}

	// Nama input/output sesuai example.py resmi model ini (WebFetch
	// terverifikasi, lihat plan): encoder input "input_features" -> output
	// tunggal (hidden states); decoder input "input_ids"+"encoder_hidden_states"
	// -> output tunggal (logits). TANPA past_key_values (use_cache=false).
	encoder, err := ort.NewDynamicAdvancedSession(modelDir+"/encoder_model_quantized.onnx",
		[]string{"input_features"}, []string{"last_hidden_state"}, opts)
	if err != nil {
		return nil, fmt.Errorf("load encoder: %w", err)
	}
	decoder, err := ort.NewDynamicAdvancedSession(modelDir+"/decoder_model_quantized.onnx",
		[]string{"input_ids", "encoder_hidden_states"}, []string{"logits"}, opts)
	if err != nil {
		encoder.Destroy()
		return nil, fmt.Errorf("load decoder: %w", err)
	}

	return &Engine{encoder: encoder, decoder: decoder, tok: tok, filters: filters, cfg: cfg}, nil
}

// Destroy melepas kedua sesi ONNX.
func (e *Engine) Destroy() {
	e.encoder.Destroy()
	e.decoder.Destroy()
}
