package resolve

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func writeMarkerFiles(t *testing.T, dir string, files []FileSpec) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(dir, f.Name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIsComplete(t *testing.T) {
	dir := t.TempDir()
	files := []FileSpec{{Name: "a.onnx"}, {Name: "b.json"}}
	if isComplete(dir, files) {
		t.Fatal("dir kosong seharusnya tidak lengkap")
	}
	writeMarkerFiles(t, dir, files)
	if !isComplete(dir, files) {
		t.Fatal("dir dgn semua marker seharusnya lengkap")
	}
}

func TestIsComplete_partial(t *testing.T) {
	dir := t.TempDir()
	files := []FileSpec{{Name: "a.onnx"}, {Name: "b.json"}}
	writeMarkerFiles(t, dir, files[:1]) // cuma satu dari dua
	if isComplete(dir, files) {
		t.Fatal("dir dgn marker sebagian seharusnya tidak lengkap")
	}
}

func TestEnsure_explicitWinsWhenComplete(t *testing.T) {
	dir := t.TempDir()
	files := []FileSpec{{Name: "a.onnx"}}
	writeMarkerFiles(t, dir, files)

	got, hashes, err := Ensure("test", Spec{Explicit: dir, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	if got != dir {
		t.Fatalf("explicit dir seharusnya menang, got %q", got)
	}
	if hashes != nil {
		t.Fatal("explicit path tidak boleh menghasilkan updatedHashes")
	}
}

func TestEnsure_explicitIncompleteErrors(t *testing.T) {
	dir := t.TempDir() // kosong = tidak lengkap
	files := []FileSpec{{Name: "a.onnx"}}
	_, _, err := Ensure("test", Spec{Explicit: dir, Files: files})
	if err == nil {
		t.Fatal("explicit dir tidak lengkap seharusnya error, bukan diam-diam unduh")
	}
}

func TestEnsure_cacheHitNoDownload(t *testing.T) {
	cacheDir := t.TempDir()
	files := []FileSpec{{Name: "a.onnx"}}
	// Simulasikan file sudah ada di cache/<kind>/.
	writeMarkerFiles(t, filepath.Join(cacheDir, "test"), files)

	got, hashes, err := Ensure("test", Spec{CacheDir: cacheDir, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(cacheDir, "test")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if hashes != nil {
		t.Fatal("cache hit tidak boleh menghasilkan updatedHashes")
	}
}

func TestEnsure_missingURLErrors(t *testing.T) {
	cacheDir := t.TempDir()
	files := []FileSpec{{Name: "a.onnx"}} // URL kosong, file belum ada
	_, _, err := Ensure("test", Spec{CacheDir: cacheDir, Files: files})
	if err == nil {
		t.Fatal("file hilang tanpa URL seharusnya error jelas, bukan panic/diam")
	}
}

func TestEnsure_downloadsAndVerifiesHash(t *testing.T) {
	const content = "hello world"
	// SHA256("hello world")
	const wantHash = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(content))
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	files := []FileSpec{{Name: "a.txt", URL: srv.URL + "/a.txt", SHA256: wantHash}}

	dir, hashes, err := Ensure("test", Spec{CacheDir: cacheDir, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != content {
		t.Fatalf("isi file tidak sesuai: %q", got)
	}
	// Hash sudah diberikan eksplisit (bukan trust-on-first) → tidak masuk updatedHashes.
	if hashes != nil {
		t.Fatal("hash yg sudah diverifikasi tidak boleh masuk updatedHashes")
	}
}

func TestEnsure_trustOnFirstDownloadRecordsHash(t *testing.T) {
	const content = "hello world"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(content))
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	files := []FileSpec{{Name: "a.txt", URL: srv.URL + "/a.txt", SHA256: ""}} // trust-on-first

	_, hashes, err := Ensure("test", Spec{CacheDir: cacheDir, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	if hashes["a.txt"] == "" {
		t.Fatal("trust-on-first-download seharusnya mengembalikan hash aktual utk disimpan")
	}
}

func TestEnsure_hashMismatchDeletesFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("isi berbeda dari yang diharapkan"))
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	files := []FileSpec{{Name: "a.txt", URL: srv.URL + "/a.txt", SHA256: "deadbeef"}}

	_, _, err := Ensure("test", Spec{CacheDir: cacheDir, Files: files})
	if err == nil {
		t.Fatal("hash mismatch seharusnya error, bukan diam-diam pakai file korup")
	}
	if _, statErr := os.Stat(filepath.Join(cacheDir, "test", "a.txt")); statErr == nil {
		t.Fatal("file dgn hash salah seharusnya dihapus, bukan dibiarkan")
	}
}

func TestExistingDir_explicitAndCache(t *testing.T) {
	files := []FileSpec{{Name: "a.onnx"}}

	// Tidak ada di mana pun.
	if got := ExistingDir("test", "", t.TempDir(), files); got != "" {
		t.Fatalf("expected kosong, got %q", got)
	}

	// Ada di cache.
	cacheDir := t.TempDir()
	writeMarkerFiles(t, filepath.Join(cacheDir, "test"), files)
	if got := ExistingDir("test", "", cacheDir, files); got != filepath.Join(cacheDir, "test") {
		t.Fatalf("seharusnya ketemu di cache, got %q", got)
	}

	// Explicit menang atas cache.
	explicitDir := t.TempDir()
	writeMarkerFiles(t, explicitDir, files)
	if got := ExistingDir("test", explicitDir, cacheDir, files); got != explicitDir {
		t.Fatalf("explicit seharusnya menang, got %q", got)
	}
}

func TestFileHashMatches(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	const helloSHA = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if !fileHashMatches(p, helloSHA) {
		t.Fatal("hash seharusnya cocok utk 'hello'")
	}
	if fileHashMatches(p, "deadbeef") {
		t.Fatal("hash seharusnya tidak cocok utk nilai yg salah")
	}
}

func TestFileHashMatches_missingFile(t *testing.T) {
	if fileHashMatches("/nonexistent/path/xyz", "anyhash") {
		t.Fatal("file hilang seharusnya tidak pernah cocok")
	}
}
