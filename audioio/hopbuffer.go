package audioio

// hopBuffer mengakumulasi sample capture (mic) & render (far, yang baru saja
// dikirim ke speaker) lalu memanggil onHop tiap kali cukup HopSize sample
// terkumpul di KEDUA sisi — INDEPENDEN dari malgo, supaya carry-over buffer
// logic bisa dites tanpa hardware audio nyata (lihat hopbuffer_test.go).
//
// Diperlukan krn callback duplex malgo bisa datang dengan framecount BERAPA
// PUN (tergantung backend/OS), sedangkan AEC (dtln.BlockShift=128) mewajibkan
// ukuran hop yang persis. Pola carry-over ini di-generalisasi dari
// tts-go/spike/aec-poc/cmd/dtln-live/main.go (pendingRender/pendingCapture).
type hopBuffer struct {
	hopSize    int
	pendingMic []float32
	pendingFar []float32
	onHop      func(mic, far []float32)
}

func newHopBuffer(hopSize int, onHop func(mic, far []float32)) *hopBuffer {
	return &hopBuffer{hopSize: hopSize, onHop: onHop}
}

// Feed menambahkan sample capture+render baru, memanggil onHop berulang kali
// selama masih cukup HopSize sample di kedua sisi. mic dan far HARUS panjang
// yang sama (sesuai framecount callback duplex yang sama).
//
// PENTING: slice yang dikirim ke onHop berbagi backing array dgn buffer
// internal — onHop TIDAK BOLEH menyimpan slice itu melampaui durasi
// panggilan (baca/copy isinya sebelum return, jangan simpan referensinya).
// Ini konsisten dgn aec.Process yang selalu meng-copy data internal (shiftBuf)
// sebelum kembali.
func (b *hopBuffer) Feed(mic, far []float32) {
	b.pendingMic = append(b.pendingMic, mic...)
	b.pendingFar = append(b.pendingFar, far...)
	for len(b.pendingMic) >= b.hopSize && len(b.pendingFar) >= b.hopSize {
		b.onHop(b.pendingMic[:b.hopSize], b.pendingFar[:b.hopSize])
		b.pendingMic = b.pendingMic[b.hopSize:]
		b.pendingFar = b.pendingFar[b.hopSize:]
	}
}
