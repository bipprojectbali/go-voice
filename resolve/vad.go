package resolve

// Resolusi model Silero VAD (deteksi ucapan + barge-in pasca-AEC). BUKAN model
// FSMN yang ada di ~/.wibu/vad/ (arsitektur berbeda) — Silero diambil dari repo
// resmi snakers4/silero-vad (MIT), lihat plan §temuan riset poin 5.

// VADFiles: marker file wajib.
var VADFiles = []string{"silero_vad.onnx"}

const (
	// VADDefaultURL: sumber default, mirror GitHub resmi (raw).
	VADDefaultURL = "https://raw.githubusercontent.com/snakers4/silero-vad/master/src/silero_vad/data/silero_vad.onnx"
)

// VADSpec: parameter resolusi model VAD dari settings/flag.
type VADSpec struct {
	Explicit string
	URL      string
	SHA256   string // "" = trust-on-first-download
	CacheDir string
}

// EnsureVAD meresolusi folder model Silero VAD.
func EnsureVAD(spec VADSpec) (dir string, updatedHashes map[string]string, err error) {
	return Ensure("vad", Spec{
		Explicit: spec.Explicit,
		CacheDir: spec.CacheDir,
		Files: []FileSpec{
			{Name: "silero_vad.onnx", URL: spec.URL, SHA256: spec.SHA256},
		},
	})
}
