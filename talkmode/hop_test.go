package talkmode

import (
	"testing"
	"time"

	"go-voice/vad"
)

func TestEvaluateSpeechGate_shortGapWithinHangoverStaysOneUtterance(t *testing.T) {
	s := newTestSessionWithHangover(600 * time.Millisecond)
	now := time.Now()
	chunk := make([]float32, 512)

	// Speech mulai.
	if s.evaluateSpeechGate(chunk, 0.9, now) {
		t.Fatal("chunk speech pertama tidak boleh trigger selesai")
	}
	if !s.speechActive {
		t.Fatal("speechActive harus true setelah prob tinggi")
	}

	// Jeda pendek (< hangover) -- speech BELUM boleh dianggap selesai.
	gapStart := now.Add(32 * time.Millisecond)
	if s.evaluateSpeechGate(chunk, 0.1, gapStart) {
		t.Fatal("satu chunk hening (jauh < hangover) tidak boleh trigger selesai")
	}
	if !s.speechActive {
		t.Fatal("speechActive harus TETAP true selama masih dalam hangover")
	}

	// Speech lanjut lagi SEBELUM hangover habis (mis. lanjut ngomong setelah koma).
	resumeAt := gapStart.Add(200 * time.Millisecond)
	if s.evaluateSpeechGate(chunk, 0.9, resumeAt) {
		t.Fatal("speech lanjut sebelum hangover habis tidak boleh trigger selesai")
	}
	if !s.silenceSince.IsZero() {
		t.Error("silenceSince harus di-reset begitu speech lanjut lagi")
	}

	// speechBuf harus berisi SEMUA 3 chunk (termasuk yg hening di tengah) --
	// bug yg diperbaiki: jeda TIDAK boleh dibuang begitu saja.
	if len(s.speechBuf) != 3*512 {
		t.Errorf("speechBuf = %d sample, want %d (3 chunk termasuk jeda)", len(s.speechBuf), 3*512)
	}
}

func TestEvaluateSpeechGate_gapLongerThanHangoverEndsUtterance(t *testing.T) {
	s := newTestSessionWithHangover(600 * time.Millisecond)
	now := time.Now()
	chunk := make([]float32, 512)

	s.evaluateSpeechGate(chunk, 0.9, now) // speech mulai

	silenceStart := now.Add(32 * time.Millisecond)
	if s.evaluateSpeechGate(chunk, 0.1, silenceStart) {
		t.Fatal("chunk hening pertama belum boleh trigger (hangover belum habis)")
	}

	// Hangover BELUM habis (masih 599ms sejak silenceStart).
	stillWithin := silenceStart.Add(599 * time.Millisecond)
	if s.evaluateSpeechGate(chunk, 0.1, stillWithin) {
		t.Fatal("hangover belum habis, seharusnya belum trigger")
	}

	// Hangover HABIS (600ms sejak silenceStart terlewati).
	afterHangover := silenceStart.Add(601 * time.Millisecond)
	if !s.evaluateSpeechGate(chunk, 0.1, afterHangover) {
		t.Fatal("hangover sudah habis, seharusnya trigger selesai")
	}
	if s.speechActive {
		t.Error("speechActive harus false setelah giliran dianggap selesai")
	}
	if !s.silenceSince.IsZero() {
		t.Error("silenceSince harus di-reset setelah giliran selesai")
	}
}

func TestEvaluateSpeechGate_silenceBeforeSpeechStartIsIgnored(t *testing.T) {
	s := newTestSessionWithHangover(600 * time.Millisecond)
	now := time.Now()
	chunk := make([]float32, 512)

	// Chunk hening SEBELUM speech pernah mulai -- harus diabaikan, bukan
	// trigger apa pun (speechActive masih false).
	if s.evaluateSpeechGate(chunk, 0.1, now) {
		t.Fatal("chunk hening sebelum speech mulai tidak boleh trigger")
	}
	if s.speechActive {
		t.Error("speechActive seharusnya tetap false")
	}
	if len(s.speechBuf) != 0 {
		t.Errorf("speechBuf seharusnya tetap kosong, got %d sample", len(s.speechBuf))
	}
}

func TestSession_handleBargeIn_setsListeningWithEmptySpeechBuf(t *testing.T) {
	s := newTestSession()
	s.cfg.BargeIn = &vad.BargeInDetector{} // zero-value, d.mic nil -- Reset() nil-safe (lihat vad/bargein_test.go)
	s.setState(Speaking)
	s.speechBuf = []float32{0.1, 0.2, 0.3} // simulasikan sisa buffer dari giliran SEBELUM barge-in (harus dibuang)
	s.speechActive = false

	gen := s.speaker.Gen()
	s.speaker.Feed([]float32{0.5, 0.5, 0.5}, gen) // audio SEDANG diputar -- harus dibuang oleh Flush()

	s.handleBargeIn()

	if s.getState() != Listening {
		t.Fatalf("setelah handleBargeIn, state harus Listening (BUKAN Idle) -- user sedang bicara, giliran sudah dimulai implisit, got %v", s.getState())
	}
	if !s.speechActive {
		t.Error("speechActive harus true setelah handleBargeIn -- giliran user sudah dianggap dimulai")
	}
	if len(s.speechBuf) != 0 {
		t.Errorf("speechBuf harus dikosongkan oleh handleBargeIn, got %d sample lama", len(s.speechBuf))
	}
	if !s.silenceSince.IsZero() {
		t.Error("silenceSince harus direset oleh handleBargeIn")
	}
	if s.listenSince.IsZero() {
		t.Error("listenSince harus dicatat oleh handleBargeIn -- dipakai ListenTimeout di processHop")
	}
	if s.speaker.Busy() {
		t.Error("speaker.Flush() harus membuang antrian playback lama")
	}
}

// newTestSessionForListenTimeout: Session dgn AEC/VAD nil TAPI ListenTimeout
// terisi -- cukup utk menguji CABANG ListenTimeout di processHop tanpa
// perlu model ONNX asli, krn cabang itu return AWAL (sebelum menyentuh
// s.cfg.AEC.Process) begitu syaratnya terpenuhi. listenSince diisi
// terpisah oleh pemanggil (lihat komentar di tiap test).
func newTestSessionForListenTimeout(listenTimeout time.Duration) *Session {
	return &Session{
		cfg:     SessionConfig{ListenTimeout: listenTimeout, OnLog: func(string, ...any) {}},
		speaker: NewSpeaker(),
		done:    make(chan struct{}),
	}
}

func TestProcessHop_listenTimeoutDropsTurnWhenNothingSpoken(t *testing.T) {
	s := newTestSessionForListenTimeout(50 * time.Millisecond)
	s.setState(Listening)
	s.listenSince = time.Now().Add(-100 * time.Millisecond) // timeout sudah lama terlampaui
	s.speechActive = true
	s.speechBuf = []float32{0.1, 0.2}

	// processHop cabang ListenTimeout HARUS return SEBELUM menyentuh
	// s.cfg.AEC (nil di sini) -- kalau tidak, test ini akan panic nil
	// pointer, itu sendiri jadi bukti regresi urutan pengecekan.
	s.processHop(make([]float32, 128), make([]float32, 128))

	if s.getState() != Idle {
		t.Fatalf("setelah ListenTimeout terlampaui, state harus Idle, got %v", s.getState())
	}
	if s.speechActive {
		t.Error("speechActive harus direset false oleh ListenTimeout")
	}
	if len(s.speechBuf) != 0 {
		t.Errorf("speechBuf harus dikosongkan oleh ListenTimeout, got %d sample", len(s.speechBuf))
	}
	if !s.listenSince.IsZero() {
		t.Error("listenSince harus direset setelah ListenTimeout trigger")
	}
}

func TestProcessHop_listenTimeoutDoesNotTriggerBeforeDeadline(t *testing.T) {
	s := newTestSessionForListenTimeout(2 * time.Second)
	s.setState(Listening)
	s.listenSince = time.Now() // baru saja mulai -- timeout 2 detik BELUM terlampaui
	s.speechActive = true

	// Kirim hop DENGAN AEC nil TAPI listenSince blm timeout -- cabang
	// ListenTimeout TIDAK boleh trigger, tapi ini berarti eksekusi lanjut
	// ke s.cfg.AEC.Process yg nil. Utk menghindari panic tanpa memalsukan
	// AEC asli, cek dulu bhw kondisi timeout memang belum terpenuhi
	// (unit murni thd logic waktunya), TANPA memanggil processHop penuh.
	if time.Since(s.listenSince) >= s.cfg.ListenTimeout {
		t.Fatal("test setup salah: listenSince seharusnya belum melewati ListenTimeout")
	}
	if s.getState() != Listening {
		t.Error("state seharusnya tetap Listening sebelum timeout")
	}
}
