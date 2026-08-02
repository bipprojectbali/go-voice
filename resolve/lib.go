package resolve

import (
	"os"
	"path/filepath"
)

// Auto-resolve libonnxruntime: pakai cache OS, unduh sekali bila belum ada,
// verifikasi SHA256 sebelum dipakai. Sama pola dgn tts-go/libresolve.go,
// disesuaikan agar dipakai bareng resolve.Ensure (single-file "aset").

const (
	// LibFileName: nama file lib di cache. Sama versi dgn yang dipakai tts-go
	// (onnxruntime_go 1.31.0 kompatibel dgn 1.26.0) — SATU salinan bisa dipakai
	// ulang lintas kedua project via cache OS yang sama kalau user mau, tapi
	// go-voice tidak bergantung ke lokasi tts-go.
	LibFileName = "libonnxruntime.1.26.0.dylib"
	// LibSHA256: hash file resmi (identik dgn tts-go/libresolve.go).
	LibSHA256 = "e51438fb319250db7cba147049ab26fe6fa842f4d6f7c849256cab57ad4cc703"
	// LibDefaultURL: sumber default; bisa ditimpa via $GOVOICE_LIB_URL / settings.
	LibDefaultURL = "https://envman.wibudev.com/api/public/storage/tts/libonnxruntime.1.26.0.dylib"
)

// LibSpec: parameter resolusi lib dari settings/flag.
type LibSpec struct {
	Explicit string // --lib / $ONNXRUNTIME_LIB — menang mutlak, tanpa validasi ulang
	URL      string
	SHA256   string // "" = trust-on-first-download
	CacheDir string
}

// EnsureLib mengembalikan (path, actualHash). actualHash terisi hanya bila baru
// diunduh dgn hash kosong (caller simpan ke settings). explicit menang tanpa unduh.
func EnsureLib(spec LibSpec) (path, actualHash string, err error) {
	if spec.Explicit != "" {
		return spec.Explicit, "", nil
	}
	dir, hashes, err := Ensure("lib", Spec{
		CacheDir: spec.CacheDir,
		Files: []FileSpec{
			{Name: LibFileName, URL: spec.URL, SHA256: spec.SHA256},
		},
	})
	if err != nil {
		return "", "", err
	}
	path = filepath.Join(dir, LibFileName)
	if h, ok := hashes[LibFileName]; ok {
		actualHash = h
	}
	return path, actualHash, nil
}

// CachedLibPath mengembalikan path lib di cache dir (belum tentu ada) — dipakai
// utk pengecekan tanpa memicu resolusi/download penuh.
func CachedLibPath(cacheBase string) (string, error) {
	base, err := resolveCacheBase(cacheBase)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "lib", LibFileName), nil
}

// ExistingLib true bila lib sudah ada (eksplisit atau cache), tanpa unduh.
func ExistingLib(explicit, cacheDir string) string {
	if explicit != "" {
		if _, err := os.Stat(explicit); err == nil {
			return explicit
		}
	}
	p, err := CachedLibPath(cacheDir)
	if err != nil {
		return ""
	}
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}
