package talkmode

import (
	"reflect"
	"testing"
)

// TestSpeaker_flushDoesNotReturnValue memverifikasi via COMPILE (bukan
// runtime) bahwa Flush() tidak punya return value — ini persis BUG LAMA yg
// dicatat di talk.py (Flush mengembalikan gen baru, pemanggil salah
// menyimpannya, membuat gen==s.gen selalu true). Kalau suatu saat seseorang
// menambah return value ke Flush(), baris ini GAGAL COMPILE (bukan gagal
// test) — sinyal paling awal & tak mungkin diabaikan.
func TestSpeaker_flushDoesNotReturnValue(t *testing.T) {
	s := NewSpeaker()
	s.Flush() // kalau Flush() py punya return value, baris ini masih valid krn
	// value dibuang - jadi verifikasi SEBENARNYA ada di reflect di bawah.
	typ := reflect.TypeOf(s.Flush)
	if typ.NumOut() != 0 {
		t.Fatalf("Flush() TIDAK BOLEH mengembalikan nilai apa pun (BUG LAMA talk.py: "+
			"pemanggil salah menyimpan return value sbg gen baru, membuat barge-in "+
			"mustahil bekerja) - NumOut()=%d", typ.NumOut())
	}
}

func TestSpeaker_feedRejectsOldGeneration(t *testing.T) {
	s := NewSpeaker()
	gen0 := s.Gen()

	s.Feed([]float32{1, 2, 3}, gen0)
	if !s.Busy() {
		t.Fatal("Feed dgn gen valid seharusnya masuk antrian")
	}

	s.Flush() // gen naik, chunk lama dibuang
	if s.Busy() {
		t.Fatal("Flush() seharusnya mengosongkan antrian")
	}

	// Chunk dgn gen LAMA (gen0) yg "masih dalam perjalanan" harus DITOLAK.
	s.Feed([]float32{9, 9, 9}, gen0)
	if s.Busy() {
		t.Fatal("Feed dgn gen LAMA (sudah di-Flush) seharusnya DITOLAK, bukan masuk antrian")
	}

	// Chunk dgn gen BARU harus diterima.
	gen1 := s.Gen()
	if gen1 == gen0 {
		t.Fatal("Gen() seharusnya berubah setelah Flush()")
	}
	s.Feed([]float32{5, 5, 5}, gen1)
	if !s.Busy() {
		t.Fatal("Feed dgn gen BARU (valid) seharusnya masuk antrian")
	}
}

func TestSpeaker_pullReturnsExactLengthWithSilencePadding(t *testing.T) {
	s := NewSpeaker()
	gen := s.Gen()
	s.Feed([]float32{1, 2, 3}, gen) // cuma 3 sample

	out := s.Pull(10) // minta 10 - harus tetap 10, sisanya silence
	if len(out) != 10 {
		t.Fatalf("Pull(10) seharusnya selalu return 10 sample, got %d", len(out))
	}
	want := []float32{1, 2, 3, 0, 0, 0, 0, 0, 0, 0}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("Pull(10) = %v, want %v", out, want)
	}
}

func TestSpeaker_pullAcrossMultipleFeedChunks(t *testing.T) {
	s := NewSpeaker()
	gen := s.Gen()
	s.Feed([]float32{1, 2}, gen)
	s.Feed([]float32{3, 4, 5}, gen)

	out := s.Pull(4)
	want := []float32{1, 2, 3, 4}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("Pull(4) = %v, want %v", out, want)
	}
	// Sisa 1 sample (5) harus tetap ada utk Pull berikutnya.
	out2 := s.Pull(2)
	want2 := []float32{5, 0}
	if !reflect.DeepEqual(out2, want2) {
		t.Fatalf("Pull(2) kedua = %v, want %v (sisa dari chunk sebelumnya)", out2, want2)
	}
}

func TestSpeaker_lastPullHadSound(t *testing.T) {
	s := NewSpeaker()
	gen := s.Gen()

	// Belum ada Feed sama sekali - Pull menghasilkan silence murni.
	s.Pull(5)
	if s.LastPullHadSound() {
		t.Fatal("Pull tanpa Feed seharusnya silence (LastPullHadSound=false)")
	}

	s.Feed([]float32{0.5, 0.5}, gen)
	s.Pull(5)
	if !s.LastPullHadSound() {
		t.Fatal("Pull dgn audio nyata seharusnya LastPullHadSound=true")
	}
}

func TestSpeaker_busyReflectsQueueAndBuf(t *testing.T) {
	s := NewSpeaker()
	if s.Busy() {
		t.Fatal("Speaker baru seharusnya tidak Busy")
	}
	gen := s.Gen()
	s.Feed([]float32{1, 2, 3}, gen)
	if !s.Busy() {
		t.Fatal("Setelah Feed, seharusnya Busy")
	}
	s.Pull(3) // habiskan semua
	if s.Busy() {
		t.Fatal("Setelah Pull menghabiskan semua data, seharusnya tidak Busy lagi")
	}
}
