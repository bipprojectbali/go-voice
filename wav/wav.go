// Package wav berisi helper baca/tulis/resample WAV PCM 16-bit — gabungan
// dari tts-go/wav.go (encode float32->WAV, streaming writer, dipakai output
// TTS) dan tts-go/spike/aec-poc/wavutil/wav.go (baca WAV->int16, dipakai
// pipeline AEC/STT). Copy+gabung, bukan import (go-voice berdiri sendiri).
package wav

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

// ReadMonoS16 membaca file WAV PCM 16-bit dan mengembalikan sample int16 +
// sample rate asli. Downmix stereo->mono (rata-rata kanal) bila filenya stereo.
func ReadMonoS16(path string) ([]int16, int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	if len(b) < 44 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, 0, errors.New("bukan file WAV yang valid")
	}

	var (
		sampleRate    int
		numChannels   int
		bitsPerSample int
		dataOffset    = -1
		dataSize      int
	)
	pos := 12
	for pos+8 <= len(b) {
		chunkID := string(b[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(b[pos+4:]))
		body := pos + 8
		switch chunkID {
		case "fmt ":
			numChannels = int(binary.LittleEndian.Uint16(b[body+2:]))
			sampleRate = int(binary.LittleEndian.Uint32(b[body+4:]))
			bitsPerSample = int(binary.LittleEndian.Uint16(b[body+14:]))
		case "data":
			dataOffset = body
			dataSize = chunkSize
		}
		pos = body + chunkSize + chunkSize%2 // chunk WAV selalu align genap
	}
	if dataOffset < 0 {
		return nil, 0, errors.New("chunk 'data' tidak ditemukan")
	}
	if bitsPerSample != 16 {
		return nil, 0, fmt.Errorf("hanya PCM 16-bit didukung, dapat %d-bit", bitsPerSample)
	}
	if numChannels < 1 {
		return nil, 0, errors.New("numChannels tidak valid")
	}

	raw := b[dataOffset : dataOffset+dataSize]
	numSamples := len(raw) / 2 / numChannels
	out := make([]int16, numSamples)
	for i := 0; i < numSamples; i++ {
		if numChannels == 1 {
			out[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
		} else {
			var sum int32
			for c := 0; c < numChannels; c++ {
				sum += int32(int16(binary.LittleEndian.Uint16(raw[(i*numChannels+c)*2:])))
			}
			out[i] = int16(sum / int32(numChannels))
		}
	}
	return out, sampleRate, nil
}

// WriteMonoS16 menulis sample int16 mono jadi file WAV PCM 16-bit standar.
func WriteMonoS16(path string, samples []int16, sampleRate int) error {
	const bitsPerSample = 16
	const numChannels = 1
	data := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(data[i*2:], uint16(s))
	}
	h := monoHeaderS16(len(data), sampleRate)
	return os.WriteFile(path, append(h, data...), 0o644)
}

func monoHeaderS16(dataSize, sampleRate int) []byte {
	const bitsPerSample = 16
	const numChannels = 1
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+dataSize))
	copy(h[8:], "WAVE")
	copy(h[12:], "fmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1) // PCM
	binary.LittleEndian.PutUint16(h[22:], numChannels)
	binary.LittleEndian.PutUint32(h[24:], uint32(sampleRate))
	binary.LittleEndian.PutUint32(h[28:], uint32(sampleRate*numChannels*bitsPerSample/8))
	binary.LittleEndian.PutUint16(h[32:], numChannels*bitsPerSample/8)
	binary.LittleEndian.PutUint16(h[34:], bitsPerSample)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(dataSize))
	return h
}

// EncodeWav mengubah samples float32 [-1,1] mono jadi byte WAV PCM 16-bit.
// Dipakai jalur output TTS (tts/engine.go menghasilkan float32).
func EncodeWav(samples []float32, sampleRate int) []byte {
	data := pcm16(samples)
	return append(monoHeaderS16(len(data), sampleRate), data...)
}

// WriteWav menulis samples float32 [-1,1] langsung ke file WAV.
func WriteWav(path string, samples []float32, sampleRate int) error {
	return os.WriteFile(path, EncodeWav(samples, sampleRate), 0o644)
}

// pcm16 mengubah samples float32 [-1,1] jadi byte PCM 16-bit little-endian (clamp).
func pcm16(samples []float32) []byte {
	buf := make([]byte, len(samples)*2)
	for i, s := range samples {
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(int16(s*32767)))
	}
	return buf
}

// StreamWriter menulis WAV secara progresif: header dulu (ukuran placeholder),
// lalu PCM tiap dipanggil Write. Close() menuliskan ukuran final.
//
// Ke file (io.WriteSeeker): header di-patch via seek-back → file WAV valid & akurat.
// Ke stdout (non-seekable): ukuran memakai placeholder 0xFFFFFFFF (maks u32) yang
// diterima kebanyakan player untuk stream; cocok untuk pipe/live playback.
type StreamWriter struct {
	w          io.Writer
	seeker     io.Seeker // non-nil bila target bisa di-seek (file)
	flusher    *bufio.Writer
	sampleRate int
	dataSize   int
}

// streamPlaceholderSize: penanda "ukuran tak diketahui" untuk stream non-seekable.
const streamPlaceholderSize = 0xFFFFFFFF

func NewStreamWriter(w io.Writer, sampleRate int) (*StreamWriter, error) {
	sw := &StreamWriter{sampleRate: sampleRate}
	if s, ok := w.(io.Seeker); ok {
		sw.seeker = s
		sw.w = w
	} else {
		bw := bufio.NewWriter(w)
		sw.flusher = bw
		sw.w = bw
	}

	header := monoHeaderS16(0, sampleRate)
	if sw.seeker == nil {
		// Non-seekable: pakai ukuran maksimum agar player tak memotong stream.
		binary.LittleEndian.PutUint32(header[4:], streamPlaceholderSize)
		binary.LittleEndian.PutUint32(header[40:], streamPlaceholderSize)
	}
	if _, err := sw.w.Write(header); err != nil {
		return nil, err
	}
	return sw, nil
}

// Write menuliskan satu blok samples sebagai PCM 16-bit.
func (sw *StreamWriter) Write(samples []float32) error {
	b := pcm16(samples)
	if _, err := sw.w.Write(b); err != nil {
		return err
	}
	sw.dataSize += len(b)
	return nil
}

// Close menuntaskan stream: flush buffer, dan untuk target seekable menulis balik
// ukuran final ke header (offset 4 = RIFF size, offset 40 = data size).
func (sw *StreamWriter) Close() error {
	if sw.flusher != nil {
		if err := sw.flusher.Flush(); err != nil {
			return err
		}
	}
	if sw.seeker == nil {
		return nil // stdout/pipe: ukuran placeholder sudah cukup
	}
	var b4 [4]byte
	binary.LittleEndian.PutUint32(b4[:], uint32(36+sw.dataSize))
	if _, err := sw.seeker.Seek(4, io.SeekStart); err != nil {
		return err
	}
	if _, err := sw.w.Write(b4[:]); err != nil {
		return err
	}
	binary.LittleEndian.PutUint32(b4[:], uint32(sw.dataSize))
	if _, err := sw.seeker.Seek(40, io.SeekStart); err != nil {
		return err
	}
	if _, err := sw.w.Write(b4[:]); err != nil {
		return err
	}
	return nil
}
