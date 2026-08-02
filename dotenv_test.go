package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnv_setsUnsetVars(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "FOO=bar\nBAZ=qux with spaces\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	os.Unsetenv("FOO")
	os.Unsetenv("BAZ")
	t.Cleanup(func() {
		os.Unsetenv("FOO")
		os.Unsetenv("BAZ")
	})

	if err := loadDotEnv(path); err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}
	if got := os.Getenv("FOO"); got != "bar" {
		t.Errorf("FOO = %q, want %q", got, "bar")
	}
	if got := os.Getenv("BAZ"); got != "qux with spaces" {
		t.Errorf("BAZ = %q, want %q", got, "qux with spaces")
	}
}

func TestLoadDotEnv_doesNotOverrideExistingEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("EXISTING=fromDotEnv\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	os.Setenv("EXISTING", "fromRealEnv")
	t.Cleanup(func() { os.Unsetenv("EXISTING") })

	if err := loadDotEnv(path); err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}
	if got := os.Getenv("EXISTING"); got != "fromRealEnv" {
		t.Errorf("env var asli OS seharusnya menang, got %q, want %q", got, "fromRealEnv")
	}
}

func TestLoadDotEnv_skipsCommentsAndBlankLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "# ini komentar\n\nGOOD=value\n  \n# lagi\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	os.Unsetenv("GOOD")
	t.Cleanup(func() { os.Unsetenv("GOOD") })

	if err := loadDotEnv(path); err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}
	if got := os.Getenv("GOOD"); got != "value" {
		t.Errorf("GOOD = %q, want %q", got, "value")
	}
}

func TestLoadDotEnv_missingFileIsNotError(t *testing.T) {
	if err := loadDotEnv("/nonexistent/path/.env"); err != nil {
		t.Fatalf("file .env tidak ada seharusnya diam, bukan error: %v", err)
	}
}

func TestLoadDotEnv_lineWithoutEqualsIgnored(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "NOEQUALSIGN\nOK=fine\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	os.Unsetenv("OK")
	t.Cleanup(func() { os.Unsetenv("OK") })

	if err := loadDotEnv(path); err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}
	if got := os.Getenv("OK"); got != "fine" {
		t.Errorf("OK = %q, want %q", got, "fine")
	}
}
