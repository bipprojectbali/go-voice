package talkmode

import (
	"testing"
	"time"
)

// newTestSession membuat Session MINIMAL (tanpa AEC/VAD/BargeIn asli) —
// cukup utk menguji waitPlaybackDone & state get/set, krn keduanya HANYA
// menyentuh s.speaker & s.state/s.mu (tidak menyentuh cfg.AEC/VAD/BargeIn
// yg butuh model ONNX asli). Pengujian Session.onHop PENUH (yg menyentuh
// AEC/VAD nyata) butuh model asli — sudah diverifikasi manual end-to-end
// (lihat catatan komit M4: go-voice talk berjalan bersih 12 detik dgn semua
// model asli, tanpa VAD.Process error setelah perbaikan buffer vadPending).
func newTestSession() *Session {
	return &Session{
		cfg:     SessionConfig{MuteTailDur: 50 * time.Millisecond, OnLog: func(string, ...any) {}},
		speaker: NewSpeaker(),
		done:    make(chan struct{}),
	}
}

// newTestSessionWithHangover: sama seperti newTestSession, tapi utk test
// evaluateSpeechGate/processHop yg butuh SpeechHangover/ListenTimeout
// terisi eksplisit (newTestSession membuat Session langsung, BYPASS
// NewSession's defaulting logic, jadi field itu nol kecuali diisi manual
// di sini).
func newTestSessionWithHangover(hangover time.Duration) *Session {
	return &Session{
		cfg:          SessionConfig{MuteTailDur: 50 * time.Millisecond, SpeechHangover: hangover, OnLog: func(string, ...any) {}},
		speaker:      NewSpeaker(),
		speechEvents: make(chan []float32, 4),
		done:         make(chan struct{}),
	}
}

func TestSession_stateGetSet(t *testing.T) {
	s := newTestSession()
	if s.getState() != Idle {
		t.Fatalf("state awal harus Idle, got %v", s.getState())
	}
	s.setState(Speaking)
	if s.getState() != Speaking {
		t.Fatalf("setState tidak tersimpan, got %v", s.getState())
	}
}
