package talkmode

import (
	"context"
	"testing"
	"time"
)

func TestBuildTurnHistory_normalCompletionHasNoSuffix(t *testing.T) {
	msgs := buildTurnHistory("halo", "hai, apa kabar?", true)
	if len(msgs) != 2 {
		t.Fatalf("len(msgs) = %d, want 2", len(msgs))
	}
	if msgs[0].Role != "user" || msgs[0].Content != "halo" {
		t.Errorf("msgs[0] = %+v, want {user halo}", msgs[0])
	}
	if msgs[1].Role != "assistant" || msgs[1].Content != "hai, apa kabar?" {
		t.Errorf("msgs[1] = %+v, want {assistant \"hai, apa kabar?\"} (TANPA suffix -- completed=true)", msgs[1])
	}
}

func TestBuildTurnHistory_interruptedHasSuffix(t *testing.T) {
	msgs := buildTurnHistory("halo", "hai, apa kabar? saya ingin menjelaskan", false)
	want := "hai, apa kabar? saya ingin menjelaskan" + interruptedSuffix
	if msgs[1].Content != want {
		t.Errorf("msgs[1].Content = %q, want %q (HARUS ada interruptedSuffix -- completed=false)", msgs[1].Content, want)
	}
}

func TestSession_waitPlaybackDone_returnsAfterQuietTail(t *testing.T) {
	s := newTestSession()
	s.setState(Speaking)

	gen := s.speaker.Gen()
	s.speaker.Feed([]float32{0.1, 0.2, 0.3}, gen) // audio pendek

	// waitPlaybackDone HANYA polling Speaker.Busy() — TIDAK memanggil Pull()
	// sendiri (itu tanggung jawab audio callback nyata, audioio.DuplexStream's
	// onData, yg terus-menerus menarik sample utk diputar speaker). Simulasikan
	// callback itu di sini via goroutine terpisah yg Pull() berkala — tanpa
	// ini, Busy() selamanya true krn tak ada yg pernah mengonsumsi antrian.
	stopPull := make(chan struct{})
	go func() {
		for {
			select {
			case <-stopPull:
				return
			default:
				s.speaker.Pull(2)
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()
	defer close(stopPull)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	start := time.Now()
	completed := s.waitPlaybackDone(ctx)
	elapsed := time.Since(start)

	if !completed {
		t.Error("waitPlaybackDone harus return true (selesai normal via tail-mute)")
	}
	if s.getState() != Idle {
		t.Fatalf("setelah waitPlaybackDone, state harus Idle, got %v", s.getState())
	}
	// Harus menunggu kira-kira MuteTailDur (bukan langsung 0, bukan juga
	// ketimeout ctx) — toleransi longgar krn ticker 20ms.
	if elapsed < s.cfg.MuteTailDur {
		t.Errorf("waitPlaybackDone kembali terlalu cepat (%v), seharusnya >= MuteTailDur (%v)", elapsed, s.cfg.MuteTailDur)
	}
	if elapsed > 1*time.Second {
		t.Errorf("waitPlaybackDone kembali terlalu lambat (%v), kemungkinan stuck", elapsed)
	}
}

func TestSession_waitPlaybackDone_stopsIfStateChangedExternally(t *testing.T) {
	s := newTestSession()
	s.setState(Speaking)
	// Simulasikan barge-in: audio sedang habis diputar TAPI state sudah
	// diubah goroutine lain (onHop) jadi Idle SEBELUM tail selesai —
	// waitPlaybackDone harus segera berhenti, bukan menunggu tail penuh.
	gen := s.speaker.Gen()
	s.speaker.Feed([]float32{0.1}, gen)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	go func() {
		time.Sleep(10 * time.Millisecond)
		s.setState(Idle) // barge-in mengubah state di tengah jalan
	}()

	start := time.Now()
	completed := s.waitPlaybackDone(ctx)
	elapsed := time.Since(start)

	// Harus berhenti SEGERA setelah state berubah (~10-30ms), BUKAN menunggu
	// MuteTailDur penuh (50ms) — waitPlaybackDone tidak boleh "menang" atas
	// perubahan state eksternal dari barge-in.
	if elapsed > 100*time.Millisecond {
		t.Errorf("waitPlaybackDone seharusnya berhenti cepat setelah state berubah eksternal, elapsed=%v", elapsed)
	}
	if completed {
		t.Error("waitPlaybackDone harus return false (diinterupsi, BUKAN selesai normal) -- dipakai processTurn utk menandai histori")
	}
}

func TestSession_waitPlaybackDone_respectsContextCancellation(t *testing.T) {
	s := newTestSession()
	s.setState(Speaking)
	gen := s.speaker.Gen()
	// Feed TERUS-MENERUS via goroutine supaya Busy() selalu true (speaker
	// tidak pernah "selesai") — satu-satunya cara waitPlaybackDone berhenti
	// adalah via ctx.Done().
	stopFeeding := make(chan struct{})
	go func() {
		for {
			select {
			case <-stopFeeding:
				return
			default:
				s.speaker.Feed([]float32{0.1, 0.1}, gen)
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()
	defer close(stopFeeding)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	completed := s.waitPlaybackDone(ctx)
	elapsed := time.Since(start)

	if elapsed > 500*time.Millisecond {
		t.Errorf("waitPlaybackDone seharusnya berhenti krn ctx timeout (~100ms), elapsed=%v", elapsed)
	}
	if completed {
		t.Error("waitPlaybackDone harus return false (ctx dibatalkan, BUKAN selesai normal)")
	}
}
