package audioio

import (
	"reflect"
	"testing"
)

// seqFloat32 menghasilkan slice float32 berisi angka berurut mulai dari start
// (memudahkan verifikasi urutan sample tidak berubah/tertukar).
func seqFloat32(start, n int) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = float32(start + i)
	}
	return out
}

func TestHopBuffer_exactMultiple(t *testing.T) {
	var gotMic, gotFar [][]float32
	hb := newHopBuffer(4, func(mic, far []float32) {
		gotMic = append(gotMic, append([]float32(nil), mic...))
		gotFar = append(gotFar, append([]float32(nil), far...))
	})

	hb.Feed(seqFloat32(0, 4), seqFloat32(100, 4))
	hb.Feed(seqFloat32(4, 4), seqFloat32(104, 4))

	if len(gotMic) != 2 {
		t.Fatalf("expected 2 hop, got %d", len(gotMic))
	}
	if !reflect.DeepEqual(gotMic[0], seqFloat32(0, 4)) {
		t.Errorf("hop 0 mic = %v, want %v", gotMic[0], seqFloat32(0, 4))
	}
	if !reflect.DeepEqual(gotFar[1], seqFloat32(104, 4)) {
		t.Errorf("hop 1 far = %v, want %v", gotFar[1], seqFloat32(104, 4))
	}
}

// TestHopBuffer_oddFramecount memverifikasi carry-over benar saat callback
// duplex datang dgn framecount TAK KELIPATAN hopSize (kasus nyata: backend
// audio OS bebas memilih ukuran buffer callback, tidak selalu selaras dgn
// ukuran hop AEC).
func TestHopBuffer_oddFramecount(t *testing.T) {
	const hopSize = 128
	var hops [][]float32
	hb := newHopBuffer(hopSize, func(mic, far []float32) {
		hops = append(hops, append([]float32(nil), mic...))
	})

	// Feed dgn framecount ganjil (mis. 200, 50, 300, 6) — total 556 = 4*128 + 44.
	sizes := []int{200, 50, 300, 6}
	pos := 0
	for _, n := range sizes {
		hb.Feed(seqFloat32(pos, n), seqFloat32(pos, n))
		pos += n
	}

	wantHops := pos / hopSize // 556/128 = 4
	if len(hops) != wantHops {
		t.Fatalf("expected %d hop (dari total %d sample), got %d", wantHops, pos, len(hops))
	}
	// Urutan sample harus tetap berurut & tidak ada yg hilang/tertukar,
	// meski datang dari potongan Feed() yg tidak selaras hopSize.
	for i, hop := range hops {
		want := seqFloat32(i*hopSize, hopSize)
		if !reflect.DeepEqual(hop, want) {
			t.Errorf("hop %d = %v, want %v", i, hop[:4], want[:4])
		}
	}
}

func TestHopBuffer_leftoverKeptForNextFeed(t *testing.T) {
	const hopSize = 10
	var hopCount int
	hb := newHopBuffer(hopSize, func(mic, far []float32) {
		hopCount++
	})

	hb.Feed(seqFloat32(0, 7), seqFloat32(0, 7)) // belum cukup 1 hop
	if hopCount != 0 {
		t.Fatalf("belum cukup data, seharusnya 0 hop, got %d", hopCount)
	}
	hb.Feed(seqFloat32(7, 3), seqFloat32(7, 3)) // total 10, pas 1 hop
	if hopCount != 1 {
		t.Fatalf("total genap 1 hop, got %d", hopCount)
	}
}

func TestHopBuffer_micFarLengthMismatchStillWorks(t *testing.T) {
	// mic dan far di real usage selalu sama panjang (dari callback duplex
	// yang sama), tapi Feed sendiri tidak boleh panic kalau suatu saat beda -
	// verifikasi ambang hop mengikuti sisi yg TERPENDEK (defensif).
	const hopSize = 5
	var calls int
	hb := newHopBuffer(hopSize, func(mic, far []float32) {
		calls++
	})
	hb.Feed(seqFloat32(0, 5), seqFloat32(0, 3)) // far cuma 3, kurang dari hopSize
	if calls != 0 {
		t.Fatalf("far belum cukup hopSize, seharusnya 0 hop, got %d", calls)
	}
	hb.Feed(nil, seqFloat32(3, 2)) // far genap jadi 5
	if calls != 1 {
		t.Fatalf("kedua sisi genap hopSize, seharusnya 1 hop, got %d", calls)
	}
}
