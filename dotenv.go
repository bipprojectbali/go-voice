package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// loadDotEnv membaca file .env sederhana (format KEY=VALUE per baris, baris
// kosong & diawali # diabaikan, TANPA dukungan quote/multiline — cukup utk
// kebutuhan project ini: user cukup taruh credential proxy LLM di .env
// tanpa export manual, lihat cmd_talk.go's resolveTalkLLM).
//
// Env var yg SUDAH di-set di process (mis. lewat `export` atau CI) SELALU
// menang — .env cuma fallback, bukan override paksa (prinsip precedence
// sama dgn flag>env>settings>default project ini: sumber yg lebih eksplisit
// tidak boleh ditimpa sumber yg lebih implisit).
//
// File tidak ada = diam (opsional, bukan requirement — user boleh tidak
// punya .env sama sekali, mode echo tetap jalan). Cuma error kalau file
// ADA tapi gagal dibaca (permission, dst).
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("baca %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue // baris tanpa "=" diabaikan diam-diam, bukan format .env yg didukung
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue // env var asli OS menang, .env cuma fallback
		}
		os.Setenv(key, value)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}
