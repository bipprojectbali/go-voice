package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"go-voice/resolve"
)

// Settings tersimpan di ~/.config/go-voice/settings.json. Pola sama dengan
// tts-go/config.go, diperluas utk 4 aset (lib + DTLN + Whisper model +
// Whisper tokenizer + VAD) — masing-masing punya URL base + peta hash
// per-file (bukan satu hash arsip seperti tts-go, krn aset di sini berupa
// beberapa file lepas per model, bukan satu tar.gz terkurasi).
//
// Precedence tetap: flag > env > settings.json > default embedded.
// Hash berpasangan dgn URL: ganti URL → hash dikosongkan → trust-on-first-
// download berikutnya (sama semantik dgn tts-go).
type Settings struct {
	LibURL    string `json:"libUrl"`
	LibSHA256 string `json:"libSha256"`

	DTLNURLBase string            `json:"dtlnUrlBase"`
	DTLNHashes  map[string]string `json:"dtlnHashes"`

	WhisperModelURLBase string            `json:"whisperModelUrlBase"`
	WhisperModelHashes  map[string]string `json:"whisperModelHashes"`

	WhisperTokenizerURLBase string            `json:"whisperTokenizerUrlBase"`
	WhisperTokenizerHashes  map[string]string `json:"whisperTokenizerHashes"`

	VADURL    string `json:"vadUrl"`
	VADSHA256 string `json:"vadSha256"`

	TTSURL    string `json:"ttsUrl"`
	TTSSHA256 string `json:"ttsSha256"`

	CacheDir string `json:"cacheDir"` // kosong = pakai cache dir OS

	// LLMEndpoint: URL base proxy LLM OpenAI-compatible (lihat
	// cmd_talk.go's resolveTalkLLM + llmhook/openai.go). API key SENGAJA
	// TIDAK dipersist di sini (walau LLM sudah diimplementasikan penuh) —
	// harus selalu datang dari flag/env tiap kali, jangan pernah ditulis
	// ke file settings.json (Rule 7: credential/secret leak).
	LLMEndpoint string `json:"llmEndpoint,omitempty"`
}

// defaultSettings mengembalikan nilai bawaan. DTLN sengaja tanpa URL default
// (lihat resolve/dtln.go) — belum ada hosting publik permanen utk model hasil
// konversi manual ini, jadi settings.json baru DIISI setelah user menjalankan
// `go-voice set-url --dtln <url>` sekali (mis. mirror pribadi mereka).
func defaultSettings() Settings {
	return Settings{
		LibURL:                  resolve.LibDefaultURL,
		LibSHA256:               resolve.LibSHA256,
		DTLNURLBase:             "",
		WhisperModelURLBase:     resolve.WhisperModelDefaultURLBase,
		WhisperTokenizerURLBase: resolve.WhisperTokenizerDefaultURLBase,
		VADURL:                  resolve.VADDefaultURL,
		TTSURL:                  resolve.TTSArchiveDefaultURL,
		TTSSHA256:               resolve.TTSArchiveSHA256,
		CacheDir:                "",
	}
}

// settingsPath mengembalikan lokasi settings.json.
// $GOVOICE_CONFIG_DIR menimpa dir config bila diset (memudahkan test).
func settingsPath() (string, error) {
	base := os.Getenv("GOVOICE_CONFIG_DIR")
	if base == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("tidak bisa menentukan config dir: %w", err)
		}
		base = filepath.Join(dir, "go-voice")
	}
	return filepath.Join(base, "settings.json"), nil
}

// loadSettings membaca settings.json. Bila belum ada, buat terisi default lalu
// kembalikan. created=true bila baru dibuat (untuk pesan first-run).
func loadSettings() (s Settings, created bool, err error) {
	path, err := settingsPath()
	if err != nil {
		return Settings{}, false, err
	}

	b, readErr := os.ReadFile(path)
	if os.IsNotExist(readErr) {
		s = defaultSettings()
		if err := saveSettings(s); err != nil {
			return Settings{}, false, err
		}
		return s, true, nil
	}
	if readErr != nil {
		return Settings{}, false, fmt.Errorf("baca settings %s: %w", path, readErr)
	}

	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}, false, fmt.Errorf("parse settings %s: %w", path, err)
	}
	s = mergeDefaults(s)
	return s, false, nil
}

// mergeDefaults mengisi URL yang kosong dengan default (forward-compat untuk
// settings lama). Hash TIDAK diisi: hash kosong bermakna trust-on-first-
// download (mis. setelah set-url ke mirror) — mengisinya akan memaksa
// verifikasi salah.
func mergeDefaults(s Settings) Settings {
	d := defaultSettings()
	if s.LibURL == "" {
		s.LibURL = d.LibURL
	}
	if s.WhisperModelURLBase == "" {
		s.WhisperModelURLBase = d.WhisperModelURLBase
	}
	if s.WhisperTokenizerURLBase == "" {
		s.WhisperTokenizerURLBase = d.WhisperTokenizerURLBase
	}
	if s.VADURL == "" {
		s.VADURL = d.VADURL
	}
	if s.TTSURL == "" {
		s.TTSURL = d.TTSURL
	}
	return s
}

// saveSettings menulis settings.json secara atomik (tulis .tmp lalu rename).
func saveSettings(s Settings) error {
	path, err := settingsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("buat config dir: %w", err)
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return fmt.Errorf("tulis settings: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("finalisasi settings: %w", err)
	}
	return nil
}
