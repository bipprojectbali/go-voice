package main

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// UX terminal: warna ANSI + spinner, semua via stdlib. Semua output UX ke stderr
// agar stdout tetap bersih untuk mode pipe.
//
// Copy dari tts-go/ui.go — logika generik, tidak spesifik domain TTS.

var useColor = shouldUseColor()

func shouldUseColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	return isTerminal(os.Stderr)
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// Kode warna ANSI. Kosong bila warna dimatikan.
func c(code, s string) string {
	if !useColor {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func bold(s string) string  { return c("1", s) }
func dim(s string) string   { return c("2", s) }
func green(s string) string { return c("32", s) }
func red(s string) string   { return c("31", s) }
func cyan(s string) string  { return c("36", s) }

// success/fail/hint: pesan berstatus ke stderr.
func printSuccess(format string, a ...any) {
	fmt.Fprintln(os.Stderr, green("✓ ")+fmt.Sprintf(format, a...))
}

func printError(format string, a ...any) {
	fmt.Fprintln(os.Stderr, red("✗ error: ")+fmt.Sprintf(format, a...))
}

func printHint(format string, a ...any) {
	fmt.Fprintln(os.Stderr, dim("  ↳ "+fmt.Sprintf(format, a...)))
}

// spinner: indikator progress animasi untuk langkah yang berjalan lama (mis.
// load model ONNX besar). Non-TTY → cukup cetak label statis sekali.
type spinner struct {
	mu    sync.Mutex
	label string
	stop  chan struct{}
	done  chan struct{}
	once  sync.Once
}

// update mengganti label spinner yang sedang berjalan (mis. progress "chunk i/N").
// Aman dipanggil dari goroutine lain. Non-TTY: cetak baris statis sekali per update.
func (s *spinner) update(label string) {
	s.mu.Lock()
	s.label = label
	s.mu.Unlock()
	if !useColor {
		fmt.Fprintln(os.Stderr, "… "+label)
	}
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func startSpinner(label string) *spinner {
	s := &spinner{label: label, stop: make(chan struct{}), done: make(chan struct{})}
	if !useColor {
		// Non-TTY: satu baris statis, tanpa animasi/escape.
		fmt.Fprintln(os.Stderr, "… "+label)
		close(s.done)
		return s
	}
	go s.run()
	return s
}

func (s *spinner) run() {
	ticker := time.NewTicker(90 * time.Millisecond)
	defer ticker.Stop()
	i := 0
	for {
		select {
		case <-s.stop:
			close(s.done)
			return
		case <-ticker.C:
			s.mu.Lock()
			label := s.label
			s.mu.Unlock()
			fmt.Fprintf(os.Stderr, "\r\x1b[K%s %s", cyan(spinnerFrames[i%len(spinnerFrames)]), label)
			i++
		}
	}
}

// succeed menghentikan spinner dan menimpanya dengan baris sukses.
func (s *spinner) succeed(msg string) {
	s.finish()
	if useColor {
		fmt.Fprintf(os.Stderr, "\r\x1b[K%s%s\n", green("✓ "), msg)
	} else {
		fmt.Fprintln(os.Stderr, "✓ "+msg)
	}
}

// finish menghentikan animasi tanpa mencetak apa pun (dipakai saat gagal).
func (s *spinner) finish() {
	s.once.Do(func() {
		if useColor {
			close(s.stop)
		}
	})
	<-s.done
	if useColor {
		fmt.Fprint(os.Stderr, "\r\x1b[K")
	}
}
