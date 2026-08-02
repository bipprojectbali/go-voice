package resolve

// Resolusi model DTLN-aec (AEC neural, via ONNX) — dua file hasil konversi
// TFLite→ONNX (lihat spike/aec-poc/cmd/dtln-probe/README.md di tts-go utk cara
// regenerasi). TIDAK ada hosting publik resmi utk versi ONNX ini (hasil
// konversi manual project ini), jadi URLDefault kosong secara sengaja —
// caller WAJIB set --dtln-dir eksplisit atau URL sendiri (mis. mirror pribadi)
// sampai model ini di-host di suatu tempat permanen.

// DTLNFiles: marker file wajib (dua stage DTLN-aec 256).
var DTLNFiles = []string{
	"dtln_aec_256_1.onnx",
	"dtln_aec_256_2.onnx",
}

// DTLNSpec: parameter resolusi model DTLN dari settings/flag.
type DTLNSpec struct {
	Explicit string
	URLBase  string // "" = tidak ada default, harus diisi eksplisit
	Hashes   map[string]string
	CacheDir string
}

// EnsureDTLN meresolusi folder model DTLN-aec ONNX.
func EnsureDTLN(spec DTLNSpec) (dir string, updatedHashes map[string]string, err error) {
	return Ensure("dtln", Spec{
		Explicit: spec.Explicit,
		CacheDir: spec.CacheDir,
		Files:    urlJoinFiles(spec.URLBase, DTLNFiles, spec.Hashes),
	})
}
