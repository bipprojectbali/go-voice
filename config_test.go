package main

import (
	"path/filepath"
	"testing"
)

// isolateConfig mengarahkan settings ke dir sementara. Pola sama dgn
// tts-go/config_test.go.
func isolateConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GOVOICE_CONFIG_DIR", dir)
	return dir
}

func TestLoadSettings_autoCreateWithDefaults(t *testing.T) {
	isolateConfig(t)
	s, created, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("first load should report created=true")
	}
	if s.LibURL == "" || s.WhisperModelURLBase == "" || s.WhisperTokenizerURLBase == "" || s.VADURL == "" {
		t.Fatal("default URL harus terisi utk lib/whisper-model/whisper-tokenizer/vad")
	}
	if s.DTLNURLBase != "" {
		t.Fatal("DTLN URL sengaja tanpa default (belum ada hosting resmi)")
	}
	if s.LibSHA256 == "" {
		t.Fatal("default lib hash harus terisi")
	}
}

func TestLoadSettings_persistsAndReloads(t *testing.T) {
	isolateConfig(t)
	if _, created, _ := loadSettings(); !created {
		t.Fatal("expected created on first load")
	}
	_, created, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("second load should not report created")
	}
}

func TestSaveLoad_roundTrip(t *testing.T) {
	isolateConfig(t)
	s := defaultSettings()
	s.WhisperModelURLBase = "https://mirror.example/whisper"
	s.WhisperModelHashes = map[string]string{"encoder_model_quantized.onnx": ""}
	s.CacheDir = "/tmp/custom"
	if err := saveSettings(s); err != nil {
		t.Fatal(err)
	}
	got, _, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.WhisperModelURLBase != s.WhisperModelURLBase || got.CacheDir != "/tmp/custom" {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
}

func TestMergeDefaults_fillsEmpty(t *testing.T) {
	s := Settings{WhisperModelURLBase: "https://x/y"} // hanya satu field terisi
	m := mergeDefaults(s)
	if m.LibURL == "" {
		t.Fatal("empty libUrl should be filled from default")
	}
	if m.VADURL == "" {
		t.Fatal("empty vadUrl should be filled from default")
	}
	if m.WhisperModelURLBase != "https://x/y" {
		t.Fatal("provided whisperModelUrlBase should be preserved")
	}
	if m.DTLNURLBase != "" {
		t.Fatal("DTLN tetap tanpa default meski mergeDefaults dipanggil")
	}
}

func TestSettingsPath_respectsEnv(t *testing.T) {
	t.Setenv("GOVOICE_CONFIG_DIR", "/custom/config")
	p, err := settingsPath()
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join("/custom/config", "settings.json") {
		t.Fatalf("GOVOICE_CONFIG_DIR should be honored, got %q", p)
	}
}

func TestRunSetURL_resetsHash(t *testing.T) {
	isolateConfig(t)
	loadSettings() // buat default

	if err := runSetURL("whisper-model", "https://mirror/whisper"); err != nil {
		t.Fatalf("set-url should succeed, got %v", err)
	}
	s, _, _ := loadSettings()
	if s.WhisperModelURLBase != "https://mirror/whisper" {
		t.Fatalf("whisperModelUrlBase not updated: %q", s.WhisperModelURLBase)
	}
	if s.WhisperModelHashes != nil {
		t.Fatal("whisperModelHashes should be reset to nil after set-url")
	}
	// Field lain tidak tersentuh.
	if s.LibURL == "" {
		t.Fatal("libUrl should be unchanged (still default)")
	}
}

func TestRunSetURL_dtln(t *testing.T) {
	isolateConfig(t)
	loadSettings()

	if err := runSetURL("dtln", "https://mirror/dtln"); err != nil {
		t.Fatalf("set-url dtln should succeed, got %v", err)
	}
	s, _, _ := loadSettings()
	if s.DTLNURLBase != "https://mirror/dtln" {
		t.Fatalf("dtlnUrlBase not updated: %q", s.DTLNURLBase)
	}
}

func TestRunSetCacheDir(t *testing.T) {
	isolateConfig(t)
	loadSettings()
	if err := runSetCacheDir("/tmp/mycache"); err != nil {
		t.Fatalf("set cache-dir should succeed, got %v", err)
	}
	s, _, _ := loadSettings()
	if s.CacheDir != "/tmp/mycache" {
		t.Fatalf("cacheDir not set: %q", s.CacheDir)
	}
}

func TestSetURLCmd_rejectsZeroOrMultiple(t *testing.T) {
	isolateConfig(t)
	// Tanpa flag apa pun → error.
	cmd := newSetURLCmd()
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err == nil {
		t.Fatal("set-url tanpa flag apa pun should error")
	}
	// Dua flag sekaligus → error.
	cmd = newSetURLCmd()
	cmd.SetArgs([]string{"--lib", "a", "--vad", "b"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("set-url dgn dua flag sekaligus should error")
	}
}
