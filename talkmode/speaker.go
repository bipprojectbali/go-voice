// Package talkmode mengorkestrasi giliran bicara full-duplex: mic-loop
// (capture+AEC+VAD+barge-in) berjalan BERSAMAAN dgn speaker-loop (playback
// TTS, bisa dibuang/diinterupsi) dan orchestration-loop (STT->LLMHook->TTS).
// Port arsitektur dari talk.py (project wibu-agent, dibaca sbg referensi,
// TIDAK disalin) — idiom Python asyncio+queue.Queue diganti goroutine+channel
// Go, tapi SEMANTIK yg sudah divalidasi empiris (generation counter, state
// machine giliran) dipertahankan persis.
package talkmode

import "sync"

// Speaker: antrian playback yang bisa DIBUANG SEKETIKA — inti mekanisme
// barge-in. Port dari talk.py's Speaker class.
//
// BUG LAMA yg dihindari (dicatat eksplisit spy tidak terulang, lihat
// talk.py komentar baris 364-372): Flush() di Python awalnya menaikkan _gen
// LALU MENGEMBALIKAN nilai baru, dan pemanggil salah menyimpannya ke
// state["gen"] — membuat kondisi `gen == self._gen` SELALU true dan barge-in
// jadi mustahil bekerja scr matematis. Perbaikan: Flush() DI SINI JUGA
// sengaja TIDAK mengembalikan nilai apa pun (return type kosong) — kalau
// pemanggil butuh generasi terkini, WAJIB panggil Gen() terpisah SETELAH
// Flush(), bukan menyimpan return value Flush() itu sendiri.
type Speaker struct {
	mu        sync.Mutex
	queue     [][]float32
	buf       []float32 // sisa sample blok terakhir yg belum genap diambil
	gen       int       // naik saat Flush; chunk generasi lama ditolak Feed
	lastSound bool      // true bila hop TERAKHIR yg di-Pull benar2 berbunyi (bukan silence)
	duckGain  float32   // skala playback saat ini; 1.0 = penuh (default)
}

// NewSpeaker membuat Speaker kosong dgn duckGain default 1.0 (penuh).
func NewSpeaker() *Speaker {
	return &Speaker{duckGain: 1.0}
}

// SetDuckGain mengubah skala playback (0.0-1.0) — dipakai session.go utk
// ducking saat status Speaking (barge-in check aktif): kecilkan volume
// speaker supaya AEC+Silero VAD bekerja lebih baik mendeteksi user menyela
// (nilai empiris talk.py DUCK_GAIN=0.5 — echo turun DAN ucapan user pasca-AEC
// justru NAIK, bukan sekadar trade-off biasa; lihat SessionConfig.DuckGain).
func (s *Speaker) SetDuckGain(g float32) {
	s.mu.Lock()
	s.duckGain = g
	s.mu.Unlock()
}

// Gen mengembalikan generasi playback yang sedang berlaku (read-only).
func (s *Speaker) Gen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

// Feed menerima PCM HANYA kalau berasal dari generasi yang masih berlaku
// (gen == s.gen saat ini). Audio dari giliran lama (gen sudah di-Flush,
// sehingga gen < s.gen) DIBUANG di sini — pemanggil harus menyimpan gen yg
// didapat dari Gen() SEBELUM mulai mengirim chunk TTS suatu giliran, lalu
// kirim gen yg SAMA itu ke tiap Feed() sepanjang giliran itu (bukan
// memanggil Gen() ulang tiap kali, krn itu bisa sudah berubah kalau Flush
// terjadi di tengah).
func (s *Speaker) Feed(pcm []float32, gen int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen == s.gen {
		s.queue = append(s.queue, pcm)
	}
}

// Flush membuang semua audio tertunda (dipanggil saat user menyela/barge-in
// terdeteksi). Menaikkan generasi supaya chunk yg MASIH DALAM PERJALANAN
// dari giliran lama (mis. goroutine TTS yg belum selesai mengirim semua
// chunk-nya) ditolak oleh Feed(). SENGAJA TIDAK mengembalikan nilai — lihat
// komentar BUG LAMA di atas.
func (s *Speaker) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gen++
	s.queue = nil
	s.buf = nil
}

// Pull mengambil persis n sample utk diputar speaker SEKARANG — dipanggil
// dari audio callback (lewat audioio.NewDuplexStream's pullPCM). Mengisi
// silence (nol) bila antrian belum cukup, TIDAK PERNAH mengembalikan slice
// lebih pendek dari n (audioio mewajibkan itu).
func (s *Speaker) Pull(n int) []float32 {
	s.mu.Lock()
	defer s.mu.Unlock()

	for len(s.buf) < n && len(s.queue) > 0 {
		s.buf = append(s.buf, s.queue[0]...)
		s.queue = s.queue[1:]
	}

	out := make([]float32, n)
	sound := false
	if len(s.buf) >= n {
		copy(out, s.buf[:n])
		s.buf = s.buf[n:]
	} else {
		copy(out, s.buf)
		s.buf = nil
	}
	for _, v := range out {
		if v != 0 {
			sound = true
			break
		}
	}
	s.lastSound = sound

	// Ducking DITERAPKAN SETELAH deteksi sound — LastPullHadSound() harus
	// merefleksikan "ada audio TTS asli antre", bukan terpengaruh besarnya
	// duckGain (mis. duckGain sangat kecil TETAP dianggap "berbunyi" utk
	// keperluan MuteTail/waitPlaybackDone di session.go).
	if s.duckGain != 1.0 {
		for i := range out {
			out[i] *= s.duckGain
		}
	}
	return out
}

// Busy: true kalau masih ada audio menunggu diputar (antrian ATAU sisa buf).
func (s *Speaker) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue) > 0 || len(s.buf) > 0
}

// LastPullHadSound: true bila panggilan Pull() TERAKHIR benar2 mengandung
// bunyi (bukan silence murni) — dipakai state.go utk menentukan kapan AI
// "benar2 selesai bicara" (playback nyata berhenti berbunyi), BUKAN sekadar
// antrian kosong (lihat catatan talk.py: response.done server != speaker
// selesai memutar — jarak keduanya bisa beberapa detik).
func (s *Speaker) LastPullHadSound() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastSound
}
