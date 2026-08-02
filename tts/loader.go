// Package tts: engine sintesis suara Supertonic — adaptasi (copy+export)
// dari tts-go/synth.go+loader.go+text.go+dsp.go. Copy, BUKAN import — sesuai
// keputusan desain "go-voice berdiri sendiri total, tts-go tetap bersih
// utk project lain".
package tts

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	ort "github.com/yalue/onnxruntime_go"
)

// Config: subset tts.json yang dipakai pipeline.
type Config struct {
	AE struct {
		SampleRate    int `json:"sample_rate"`
		BaseChunkSize int `json:"base_chunk_size"`
	} `json:"ae"`
	TTL struct {
		LatentDim           int `json:"latent_dim"`
		ChunkCompressFactor int `json:"chunk_compress_factor"`
	} `json:"ttl"`
}

type styleTensorJSON struct {
	Data json.RawMessage `json:"data"`
	Dims []int64         `json:"dims"`
}

type voiceStyleJSON struct {
	StyleTTL styleTensorJSON `json:"style_ttl"`
	StyleDP  styleTensorJSON `json:"style_dp"`
}

func loadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read tts.json: %w", err)
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse tts.json: %w", err)
	}
	if c.AE.SampleRate == 0 {
		return nil, fmt.Errorf("tts.json: sample_rate missing")
	}
	return &c, nil
}

func loadIndexer(path string) ([]int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read unicode_indexer.json: %w", err)
	}
	var arr []int
	if err := json.Unmarshal(b, &arr); err != nil {
		return nil, fmt.Errorf("parse unicode_indexer.json: %w", err)
	}
	return arr, nil
}

// Voice memegang tensor voice style yang siap dipakai berulang.
type Voice struct {
	ttlTensor *ort.Tensor[float32]
	dpTensor  *ort.Tensor[float32]
}

// Destroy melepas tensor voice.
func (s *Voice) Destroy() {
	if s.ttlTensor != nil {
		s.ttlTensor.Destroy()
	}
	if s.dpTensor != nil {
		s.dpTensor.Destroy()
	}
}

// LoadVoice membaca file voice_styles/<id>.json.
func LoadVoice(path string) (*Voice, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read voice %s: %w", path, err)
	}
	var v voiceStyleJSON
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("parse voice: %w", err)
	}
	ttlData := flattenFloat(v.StyleTTL.Data)
	dpData := flattenFloat(v.StyleDP.Data)
	ttlT, err := ort.NewTensor(ort.NewShape(v.StyleTTL.Dims...), ttlData)
	if err != nil {
		return nil, fmt.Errorf("style_ttl tensor: %w", err)
	}
	dpT, err := ort.NewTensor(ort.NewShape(v.StyleDP.Dims...), dpData)
	if err != nil {
		ttlT.Destroy()
		return nil, fmt.Errorf("style_dp tensor: %w", err)
	}
	return &Voice{ttlTensor: ttlT, dpTensor: dpT}, nil
}

// flattenFloat meratakan nested JSON array float dengan kedalaman berapa pun.
func flattenFloat(raw json.RawMessage) []float32 {
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	var out []float32
	var walk func(interface{})
	walk = func(v interface{}) {
		switch x := v.(type) {
		case []interface{}:
			for _, e := range x {
				walk(e)
			}
		case float64:
			out = append(out, float32(x))
		}
	}
	walk(v)
	return out
}

// ListVoices mengembalikan id voice tersedia (nama file tanpa .json), terurut.
func ListVoices(voiceDir string) ([]string, error) {
	entries, err := os.ReadDir(voiceDir)
	if err != nil {
		return nil, fmt.Errorf("read voice dir: %w", err)
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		ids = append(ids, strings.TrimSuffix(e.Name(), ".json"))
	}
	sort.Strings(ids)
	return ids, nil
}
