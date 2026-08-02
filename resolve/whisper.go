package resolve

// Resolusi model Whisper (encoder+decoder ONNX) dan tokenizer BPE-nya —
// SENGAJA dua aset terpisah krn berasal dari repo HuggingFace berbeda:
// model ONNX dari asmud/cahya-whisper-medium-onnx (tidak menyertakan
// tokenizer), tokenizer dari base model cahya/whisper-medium-id.
// Lihat catatan riset di plan: repo model ONNX HANYA berisi config.json +
// encoder/decoder .onnx + generation_config.json — vocab.json/merges.txt/dst
// TIDAK ada di situ.

// WhisperModelFiles: marker file wajib utk model ONNX Whisper.
var WhisperModelFiles = []string{
	"config.json",
	"generation_config.json",
	"encoder_model_quantized.onnx",
	"decoder_model_quantized.onnx",
}

// WhisperTokenizerFiles: marker file wajib utk tokenizer BPE (dari base model,
// repo terpisah dari model ONNX). preprocessor_config.json WAJIB ada di sini
// (bukan cuma tokenizer) krn stt/mel.go butuh mel_filters dari situ.
var WhisperTokenizerFiles = []string{
	"vocab.json",
	"merges.txt",
	"added_tokens.json",
	"special_tokens_map.json",
	"tokenizer_config.json",
	"normalizer.json",
	"preprocessor_config.json",
}

const (
	// WhisperModelDefaultURLBase: sumber default model ONNX (tanpa hash per-file
	// krn ukurannya besar/quantized — trust-on-first-download berlaku per file,
	// caller simpan hash tiap file ke settings setelah unduhan pertama).
	WhisperModelDefaultURLBase = "https://huggingface.co/asmud/cahya-whisper-medium-onnx/resolve/main"
	// WhisperTokenizerDefaultURLBase: sumber default tokenizer (repo base model
	// fine-tune, BUKAN repo ONNX).
	WhisperTokenizerDefaultURLBase = "https://huggingface.co/cahya/whisper-medium-id/resolve/main"
)

// WhisperSpec: parameter resolusi model+tokenizer Whisper dari settings/flag.
// Hash per-file (map nama file → SHA256) krn tiap file diverifikasi terpisah.
type WhisperSpec struct {
	ModelExplicit     string
	ModelURLBase      string
	ModelHashes       map[string]string // "" per key = trust-on-first
	TokenizerExplicit string
	TokenizerURLBase  string
	TokenizerHashes   map[string]string
	CacheDir          string
}

// EnsureWhisperModel meresolusi folder model ONNX (encoder+decoder+config).
func EnsureWhisperModel(spec WhisperSpec) (dir string, updatedHashes map[string]string, err error) {
	return Ensure("whisper-model", Spec{
		Explicit: spec.ModelExplicit,
		CacheDir: spec.CacheDir,
		Files:    urlJoinFiles(spec.ModelURLBase, WhisperModelFiles, spec.ModelHashes),
	})
}

// EnsureWhisperTokenizer meresolusi folder tokenizer BPE.
func EnsureWhisperTokenizer(spec WhisperSpec) (dir string, updatedHashes map[string]string, err error) {
	return Ensure("whisper-tokenizer", Spec{
		Explicit: spec.TokenizerExplicit,
		CacheDir: spec.CacheDir,
		Files:    urlJoinFiles(spec.TokenizerURLBase, WhisperTokenizerFiles, spec.TokenizerHashes),
	})
}

// urlJoinFiles membangun []FileSpec dari daftar nama file + base URL + peta hash.
func urlJoinFiles(urlBase string, names []string, hashes map[string]string) []FileSpec {
	out := make([]FileSpec, len(names))
	for i, name := range names {
		url := ""
		if urlBase != "" {
			url = urlBase + "/" + name
		}
		out[i] = FileSpec{Name: name, URL: url, SHA256: hashes[name]}
	}
	return out
}
