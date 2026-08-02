package tts

import (
	"fmt"
	"math"
	"math/rand"
	"path/filepath"

	ort "github.com/yalue/onnxruntime_go"
)

// Engine memegang 4 sesi ONNX (Supertonic) + config + indexer. Reusable
// lintas panggilan Synthesize. Adaptasi tts-go/synth.go's engine (unexported)
// jadi Engine (exported) — sisanya logika identik.
type Engine struct {
	cfg     *Config
	indexer []int
	dp      *ort.DynamicAdvancedSession
	textEnc *ort.DynamicAdvancedSession
	vecEst  *ort.DynamicAdvancedSession
	vocoder *ort.DynamicAdvancedSession
}

// NewEngine memuat 4 model ONNX Supertonic dari onnxDir.
func NewEngine(onnxDir string) (*Engine, error) {
	cfg, err := loadConfig(filepath.Join(onnxDir, "tts.json"))
	if err != nil {
		return nil, err
	}
	indexer, err := loadIndexer(filepath.Join(onnxDir, "unicode_indexer.json"))
	if err != nil {
		return nil, err
	}
	e := &Engine{cfg: cfg, indexer: indexer}

	// IntraOpNumThreads=2: TANPA ini, default ONNX Runtime membuat thread
	// pool seukuran SELURUH core CPU fisik PER session -- dgn 4 session di
	// sini DAN 7 session ONNX lain aktif bersamaan di talk-mode (lihat
	// komentar lebih lengkap di aec/dtlnaec.go), itu thread oversubscription
	// parah yg terbukti menyebabkan talkmode/session.go's hopWorker
	// kelaparan CPU di jalan nyata. Nilai 2 (bukan 1) krn TTS tetap perlu
	// generate secepat mungkin per giliran (bukan real-time-kritis spt AEC,
	// tapi user tetap menunggu), tapi jauh di bawah default (8 core).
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

	if e.dp, err = ort.NewDynamicAdvancedSession(filepath.Join(onnxDir, "duration_predictor.onnx"),
		[]string{"text_ids", "style_dp", "text_mask"}, []string{"duration"}, opts); err != nil {
		return nil, fmt.Errorf("load duration_predictor: %w", err)
	}
	if e.textEnc, err = ort.NewDynamicAdvancedSession(filepath.Join(onnxDir, "text_encoder.onnx"),
		[]string{"text_ids", "style_ttl", "text_mask"}, []string{"text_emb"}, opts); err != nil {
		return nil, fmt.Errorf("load text_encoder: %w", err)
	}
	if e.vecEst, err = ort.NewDynamicAdvancedSession(filepath.Join(onnxDir, "vector_estimator.onnx"),
		[]string{"noisy_latent", "text_emb", "style_ttl", "text_mask", "latent_mask", "total_step", "current_step"},
		[]string{"denoised_latent"}, opts); err != nil {
		return nil, fmt.Errorf("load vector_estimator: %w", err)
	}
	if e.vocoder, err = ort.NewDynamicAdvancedSession(filepath.Join(onnxDir, "vocoder.onnx"),
		[]string{"latent"}, []string{"wav_tts"}, opts); err != nil {
		return nil, fmt.Errorf("load vocoder: %w", err)
	}
	return e, nil
}

// Destroy melepas 4 sesi ONNX.
func (e *Engine) Destroy() {
	for _, s := range []*ort.DynamicAdvancedSession{e.dp, e.textEnc, e.vecEst, e.vocoder} {
		if s != nil {
			s.Destroy()
		}
	}
}

// SampleRate mengembalikan sample rate output engine (dari tts.json).
func (e *Engine) SampleRate() int { return e.cfg.AE.SampleRate }

// SynthParams: parameter inferensi satu permintaan.
type SynthParams struct {
	Lang      string
	TotalStep int
	Speed     float64 // tempo (>1 lebih cepat)
	Pitch     float64 // geser nada dalam semitone (0 = tak berubah)
	Gain      float64 // faktor amplitudo linear (1.0 = tak berubah)
	Seed      int64
}

// DefaultSynthParams: nilai wajar utk talk-mode (balasan percakapan pendek,
// tanpa pitch/gain shift — itu utk `go-voice tts` batch command, bukan
// talk-mode yg fokus latensi rendah).
func DefaultSynthParams(lang string, seed int64) SynthParams {
	return SynthParams{Lang: lang, TotalStep: 8, Speed: 1.0, Pitch: 0, Gain: 1.0, Seed: seed}
}

// Synthesize memproses teks penuh secara batch: kumpulkan semua chunk lalu
// terapkan pitch resample & gain global. v1 talk-mode TIDAK pakai streaming
// per-chunk (beda dari tts-go/main.go's streamSynth) — sesuai keputusan
// desain "dapat full reply string dulu, synth sekali" utk kesederhanaan v1.
func (e *Engine) Synthesize(text string, voice *Voice, p SynthParams) ([]float32, error) {
	sampleRate := e.cfg.AE.SampleRate
	chunks := chunkText(text, maxLenForLang(p.Lang))
	rng := rand.New(rand.NewSource(p.Seed))

	r := semitoneRatio(p.Pitch)
	mp := p
	if r != 1.0 {
		mp.Speed = p.Speed / r
	}

	silenceLen := int(0.3 * float64(sampleRate))
	var out []float32
	for i, chunk := range chunks {
		wav, err := e.inferChunk(chunk, voice, mp, rng)
		if err != nil {
			return nil, fmt.Errorf("chunk %d/%d: %w", i+1, len(chunks), err)
		}
		if i > 0 {
			out = append(out, make([]float32, silenceLen)...)
		}
		out = append(out, wav...)
	}

	if r := semitoneRatio(p.Pitch); r != 1.0 {
		out = resampleLinear(out, r)
	}
	if p.Gain != 1.0 {
		applyGain(out, p.Gain)
	}
	return out, nil
}

// inferChunk menjalankan pipeline 4-model untuk satu chunk (<= maxLen).
func (e *Engine) inferChunk(text string, voice *Voice, p SynthParams, rng *rand.Rand) ([]float32, error) {
	cfg := e.cfg
	sampleRate := cfg.AE.SampleRate

	processed := preprocessText(text, p.Lang)
	textIds := tokenize(processed, e.indexer)
	tLen := int64(len(textIds))
	textMask := make([]float32, tLen)
	for i := range textMask {
		textMask[i] = 1.0
	}

	idsTensor, err := ort.NewTensor(ort.NewShape(1, tLen), textIds)
	if err != nil {
		return nil, err
	}
	defer idsTensor.Destroy()
	maskTensor, err := ort.NewTensor(ort.NewShape(1, 1, tLen), textMask)
	if err != nil {
		return nil, err
	}
	defer maskTensor.Destroy()

	durOut := []ort.Value{nil}
	if err := e.dp.Run([]ort.Value{idsTensor, voice.dpTensor, maskTensor}, durOut); err != nil {
		return nil, fmt.Errorf("duration_predictor: %w", err)
	}
	durTensor := durOut[0].(*ort.Tensor[float32])
	duration := float64(durTensor.GetData()[0]) / p.Speed
	durTensor.Destroy()

	embOut := []ort.Value{nil}
	if err := e.textEnc.Run([]ort.Value{idsTensor, voice.ttlTensor, maskTensor}, embOut); err != nil {
		return nil, fmt.Errorf("text_encoder: %w", err)
	}
	textEmb := embOut[0].(*ort.Tensor[float32])
	defer textEmb.Destroy()

	chunkSize := cfg.AE.BaseChunkSize * cfg.TTL.ChunkCompressFactor
	wavLen := int(duration * float64(sampleRate))
	latentLen := (wavLen + chunkSize - 1) / chunkSize
	if latentLen < 1 {
		latentLen = 1
	}
	latentDim := cfg.TTL.LatentDim * cfg.TTL.ChunkCompressFactor

	latentMask := make([]float32, latentLen)
	maskLatentLen := (wavLen + chunkSize - 1) / chunkSize
	for i := 0; i < latentLen && i < maskLatentLen; i++ {
		latentMask[i] = 1.0
	}

	noisy := make([]float32, latentDim*latentLen)
	for d := 0; d < latentDim; d++ {
		for t := 0; t < latentLen; t++ {
			u1 := math.Max(1e-10, rng.Float64())
			u2 := rng.Float64()
			n := math.Sqrt(-2.0*math.Log(u1)) * math.Cos(2.0*math.Pi*u2)
			noisy[d*latentLen+t] = float32(n) * latentMask[t]
		}
	}

	latentMaskTensor, err := ort.NewTensor(ort.NewShape(1, 1, int64(latentLen)), latentMask)
	if err != nil {
		return nil, err
	}
	defer latentMaskTensor.Destroy()
	totalStepTensor, err := ort.NewTensor(ort.NewShape(1), []float32{float32(p.TotalStep)})
	if err != nil {
		return nil, err
	}
	defer totalStepTensor.Destroy()

	latentShape := ort.NewShape(1, int64(latentDim), int64(latentLen))
	for step := 0; step < p.TotalStep; step++ {
		noisyTensor, err := ort.NewTensor(latentShape, noisy)
		if err != nil {
			return nil, err
		}
		curStepTensor, _ := ort.NewTensor(ort.NewShape(1), []float32{float32(step)})
		denOut := []ort.Value{nil}
		err = e.vecEst.Run(
			[]ort.Value{noisyTensor, textEmb, voice.ttlTensor, maskTensor, latentMaskTensor, totalStepTensor, curStepTensor},
			denOut)
		noisyTensor.Destroy()
		curStepTensor.Destroy()
		if err != nil {
			return nil, fmt.Errorf("vector_estimator step %d: %w", step, err)
		}
		den := denOut[0].(*ort.Tensor[float32])
		copy(noisy, den.GetData())
		den.Destroy()
	}

	finalLatent, err := ort.NewTensor(latentShape, noisy)
	if err != nil {
		return nil, err
	}
	defer finalLatent.Destroy()
	wavOut := []ort.Value{nil}
	if err := e.vocoder.Run([]ort.Value{finalLatent}, wavOut); err != nil {
		return nil, fmt.Errorf("vocoder: %w", err)
	}
	wavTensor := wavOut[0].(*ort.Tensor[float32])
	defer wavTensor.Destroy()

	data := wavTensor.GetData()
	wav := make([]float32, len(data))
	copy(wav, data)
	return wav, nil
}
