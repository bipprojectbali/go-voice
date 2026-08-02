// Package resolve menggeneralisasi pola tts-go/libresolve.go +
// tts-go/modelresolve.go: cari lokal → cache OS → unduh+verifikasi SHA256.
//
// Beda dari tts-go: aset go-voice datang sebagai file lepas dari beberapa repo
// HuggingFace berbeda (bukan satu arsip tar.gz terkurasi), jadi resolver di
// sini mengunduh per-file (FileSpec), bukan extract arsip. Tiap file punya
// pasangan URL+SHA256 sendiri — trust-on-first-download berlaku per file.
package resolve

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// FileSpec: satu file yang wajib ada dalam sebuah aset (mis. "vocab.json").
type FileSpec struct {
	// Name: path relatif di dalam folder aset, mis. "encoder_model_quantized.onnx".
	Name string
	// URL: sumber unduh. Kosong = tidak bisa diunduh (harus disediakan manual).
	URL string
	// SHA256: hash yang diharapkan. Kosong = trust-on-first-download.
	SHA256 string
}

// Spec: parameter resolusi satu aset (kumpulan file) dari settings/flag.
type Spec struct {
	Explicit string     // --xxx-dir / $XXX_DIR — dipakai bila lengkap
	CacheDir string     // basis cache eksplisit; "" = default OS
	Files    []FileSpec // daftar file yang wajib ada + cara unduhnya
}

// resolveCacheBase menentukan direktori cache: eksplisit → $GOVOICE_CACHE_DIR →
// cache dir OS/go-voice. Sama pola dgn tts-go/libresolve.go resolveCacheBase.
func resolveCacheBase(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if env := os.Getenv("GOVOICE_CACHE_DIR"); env != "" {
		return env, nil
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("tidak bisa menentukan cache dir: %w", err)
	}
	return filepath.Join(dir, "go-voice"), nil
}

// isComplete true bila semua file di spec.Files ada di dir.
func isComplete(dir string, files []FileSpec) bool {
	for _, f := range files {
		if _, err := os.Stat(filepath.Join(dir, f.Name)); err != nil {
			return false
		}
	}
	return true
}

// Ensure mengembalikan (dir, updatedHashes, err). updatedHashes berisi hash
// aktual utk file yang baru diunduh dgn SHA256 kosong (caller simpan ke
// settings, sama pola trust-on-first-download tts-go). key = FileSpec.Name.
//
// Urutan resolusi:
//  1. explicit (flag/env) — dipakai bila LENGKAP, error jelas bila tidak (jangan
//     diam-diam unduh menimpa direktori yang sengaja ditunjuk user).
//  2. cache OS — dipakai bila lengkap.
//  3. unduh file yang belum ada/tidak valid ke cache, verifikasi/rekam hash.
func Ensure(kind string, spec Spec) (dir string, updatedHashes map[string]string, err error) {
	if spec.Explicit != "" {
		if !isComplete(spec.Explicit, spec.Files) {
			return "", nil, fmt.Errorf("%s dir %q tidak lengkap (file wajib hilang)", kind, spec.Explicit)
		}
		return spec.Explicit, nil, nil
	}

	base, err := resolveCacheBase(spec.CacheDir)
	if err != nil {
		return "", nil, err
	}
	dir = filepath.Join(base, kind)

	updatedHashes = make(map[string]string)
	for _, f := range spec.Files {
		path := filepath.Join(dir, f.Name)
		if f.SHA256 != "" && fileHashMatches(path, f.SHA256) {
			continue // sudah ada & valid
		}
		if f.SHA256 == "" {
			if _, statErr := os.Stat(path); statErr == nil {
				continue // trust-on-first: sekadar ada sudah cukup
			}
		}
		if f.URL == "" {
			return "", nil, fmt.Errorf("%s: file %q hilang & URL kosong — sediakan manual di %s atau set URL", kind, f.Name, path)
		}
		got, err := downloadFile(f.URL, path)
		if err != nil {
			return "", nil, fmt.Errorf("%s: unduh %s: %w", kind, f.Name, err)
		}
		if f.SHA256 != "" && got != f.SHA256 {
			os.Remove(path)
			return "", nil, fmt.Errorf("%s: %s gagal verifikasi SHA256 (mungkin korup/berubah) — dihapus", kind, f.Name)
		}
		if f.SHA256 == "" {
			updatedHashes[f.Name] = got
		}
	}

	if !isComplete(dir, spec.Files) {
		return "", nil, fmt.Errorf("%s: hasil resolusi tidak lengkap di %s", kind, dir)
	}
	if len(updatedHashes) == 0 {
		updatedHashes = nil
	}
	return dir, updatedHashes, nil
}

// ExistingDir mengembalikan dir aset yang SUDAH lengkap (tanpa unduh):
// eksplisit → cache. "" bila belum ada di mana pun. Dipakai utk perintah
// info/list yang tak boleh memicu download (pola tts-go existingModelDir).
func ExistingDir(kind string, explicit, cacheDir string, files []FileSpec) string {
	if explicit != "" && isComplete(explicit, files) {
		return explicit
	}
	base, err := resolveCacheBase(cacheDir)
	if err != nil {
		return ""
	}
	dir := filepath.Join(base, kind)
	if isComplete(dir, files) {
		return dir
	}
	return ""
}

// downloadFile mengunduh url ke dest secara atomik (tulis .tmp lalu rename),
// mengembalikan SHA256 hex hasil unduhan. Sama pola dgn tts-go downloadLib,
// tapi tanpa spinner khusus per-file (caller besar boleh bungkus sendiri).
func downloadFile(url, dest string) (sha256hex string, err error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", fmt.Errorf("buat dir: %w", err)
	}

	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return "", fmt.Errorf("HTTP GET %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d dari %s", resp.StatusCode, url)
	}

	tmp := dest + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", fmt.Errorf("buat file sementara: %w", err)
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, h), resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("tulis file: %w", copyErr)
	}
	if closeErr != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("tutup file: %w", closeErr)
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("finalisasi file: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// fileHash mengembalikan SHA256 hex file, atau "" bila gagal baca.
func fileHash(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fileHashMatches true bila file ada dan SHA256-nya == want.
func fileHashMatches(path, want string) bool {
	return fileHash(path) == want
}
