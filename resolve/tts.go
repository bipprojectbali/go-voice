package resolve

// Resolusi model TTS Supertonic — arsip tar.gz terkurasi (sama sumber dgn
// tts-go, hash & URL disalin dari tts-go/modelresolve.go). Beda dari model
// Whisper/DTLN/VAD (file lepas) krn tts-go SUDAH menyediakan arsip minimal
// terkurasi via scripts/build-model-archive.sh.

// TTSMarkerFiles: subset file penanda cukup utk verifikasi cepat (sama pola
// tts-go/modelresolve.go modelMarkerFiles — bukan hash penuh tiap file).
var TTSMarkerFiles = []string{
	"onnx/vector_estimator.onnx",
	"onnx/tts.json",
	"onnx/unicode_indexer.json",
	"voice_styles/M1.json",
}

const (
	// TTSArchiveSHA256 & TTSArchiveDefaultURL: SAMA PERSIS dgn
	// tts-go/modelresolve.go (modelArchiveSHA256/modelDefaultURL) — arsip
	// model Supertonic yg sama dipakai kedua project (bukan disalin utk
	// dependency, tapi krn source modelnya memang identik).
	TTSArchiveSHA256     = "8eaa3ab1ecc64a4242a9b6a04bb25a6d2240b3989276ee00f59e9adc6701c234"
	TTSArchiveDefaultURL = "https://envman.wibudev.com/api/public/storage/tts/supertonic-model-min.tar.gz"
)

// TTSSpec: parameter resolusi model TTS dari settings/flag.
type TTSSpec struct {
	Explicit string
	URL      string
	SHA256   string // "" = trust-on-first-download
	CacheDir string
}

// EnsureTTSModel meresolusi folder model TTS Supertonic (onnx/ + voice_styles/).
func EnsureTTSModel(spec TTSSpec) (dir, actualHash string, err error) {
	return EnsureArchive("tts-model", ArchiveSpec{
		Explicit:    spec.Explicit,
		URL:         spec.URL,
		SHA256:      spec.SHA256,
		CacheDir:    spec.CacheDir,
		MarkerFiles: TTSMarkerFiles,
	})
}
