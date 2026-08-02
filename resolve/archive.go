package resolve

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Resolusi model dari SATU arsip tar.gz terkurasi (beda dari resolve.go's
// Ensure yg mengunduh banyak file lepas) — dipakai utk model TTS Supertonic
// (tts-go punya arsip minimal, pola sama persis dgn tts-go/modelresolve.go).

// ArchiveSpec: parameter resolusi model dari arsip tar.gz.
type ArchiveSpec struct {
	Explicit    string
	URL         string
	SHA256      string // "" = trust-on-first-download
	CacheDir    string
	MarkerFiles []string // file yg wajib ada stlh extract, utk verifikasi cepat tanpa re-hash penuh
}

// EnsureArchive mengembalikan (dir, actualHash). actualHash terisi bila arsip
// baru diunduh dgn hash kosong (caller simpan ke settings, trust-on-first).
func EnsureArchive(kind string, spec ArchiveSpec) (dir, actualHash string, err error) {
	if spec.Explicit != "" {
		if !archiveMarkersComplete(spec.Explicit, spec.MarkerFiles) {
			return "", "", fmt.Errorf("%s dir %q tidak lengkap (file wajib hilang)", kind, spec.Explicit)
		}
		return spec.Explicit, "", nil
	}

	base, err := resolveCacheBase(spec.CacheDir)
	if err != nil {
		return "", "", err
	}
	dest := filepath.Join(base, kind)

	if archiveMarkersComplete(dest, spec.MarkerFiles) {
		return dest, "", nil
	}

	if spec.URL == "" {
		return "", "", fmt.Errorf("%s: model tidak ditemukan & URL kosong — set --%s-dir atau ubah URL", kind, kind)
	}

	got, err := downloadAndExtractArchive(spec.URL, spec.SHA256, dest)
	if err != nil {
		return "", "", err
	}
	if !archiveMarkersComplete(dest, spec.MarkerFiles) {
		return "", "", fmt.Errorf("%s: hasil extract tidak lengkap di %s", kind, dest)
	}
	if spec.SHA256 == "" {
		return dest, got, nil
	}
	return dest, "", nil
}

func archiveMarkersComplete(dir string, markers []string) bool {
	for _, m := range markers {
		if _, err := os.Stat(filepath.Join(dir, m)); err != nil {
			return false
		}
	}
	return true
}

// downloadAndExtractArchive mengunduh arsip tar.gz, verifikasi SHA256 saat
// streaming, extract ke destDir (atomik: extract ke dir sementara lalu
// rename). Sama pola dgn tts-go/modelresolve.go downloadAndExtractModel.
func downloadAndExtractArchive(url, wantHash, destDir string) (string, error) {
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return "", fmt.Errorf("unduh dari %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unduh: HTTP %d dari %s", resp.StatusCode, url)
	}

	if err := os.MkdirAll(filepath.Dir(destDir), 0o755); err != nil {
		return "", fmt.Errorf("buat cache dir: %w", err)
	}
	tmpArchive := destDir + ".download.tar.gz"
	af, err := os.Create(tmpArchive)
	if err != nil {
		return "", fmt.Errorf("buat arsip sementara: %w", err)
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(af, h), resp.Body)
	af.Close()
	if copyErr != nil {
		os.Remove(tmpArchive)
		return "", fmt.Errorf("unduh arsip: %w", copyErr)
	}

	got := hex.EncodeToString(h.Sum(nil))
	if wantHash != "" && got != wantHash {
		os.Remove(tmpArchive)
		return "", fmt.Errorf("arsip gagal verifikasi SHA256 (mungkin korup/berubah)")
	}

	tmpDir := destDir + ".extract"
	os.RemoveAll(tmpDir)
	if err := extractTarGz(tmpArchive, tmpDir); err != nil {
		os.Remove(tmpArchive)
		os.RemoveAll(tmpDir)
		return "", fmt.Errorf("ekstrak arsip: %w", err)
	}
	os.Remove(tmpArchive)
	os.RemoveAll(destDir)
	if err := os.Rename(tmpDir, destDir); err != nil {
		os.RemoveAll(tmpDir)
		return "", fmt.Errorf("finalisasi: %w", err)
	}
	return got, nil
}

// extractTarGz mengekstrak arsip tar.gz ke destDir dengan proteksi Zip Slip.
// Copy dari tts-go/modelresolve.go extractTarGz.
func extractTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("gzip: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("baca tar: %w", err)
		}

		target := filepath.Join(destDir, hdr.Name)
		if !strings.HasPrefix(target, filepath.Clean(destDir)+string(os.PathSeparator)) {
			return fmt.Errorf("entri tar tidak aman: %q", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
		}
	}
	return nil
}
