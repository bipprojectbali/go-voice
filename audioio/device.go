// Package audioio membungkus capture mic + playback speaker BERSAMAAN
// (full-duplex, via malgo/miniaudio) menjadi API reusable — generalisasi dari
// tts-go/spike/aec-poc/cmd/dtln-live/main.go (yang tadinya command sekali
// pakai untuk PoC, sekarang jadi package yang dipakai talkmode/).
package audioio

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"

	"github.com/gen2brain/malgo"
)

// DuplexConfig: parameter device audio full-duplex.
type DuplexConfig struct {
	// SampleRate: harus cocok dgn kebutuhan AEC (aec.SampleRate = 16000).
	SampleRate int
	// HopSize: ukuran hop tetap yg dikirim ke OnHop (aec.BlockShift = 128).
	HopSize int
	// OnHop dipanggil tiap kali cukup HopSize sample terkumpul di kedua sisi
	// (mic capture & far-end yang barusan dikirim ke speaker). Kembalikan
	// sample float32 [-1,1] yang akan DIPUTAR speaker BERIKUTNYA — bukan
	// audio saat ini (lihat NextPlayback di DuplexStream utk detail alur).
	OnHop func(mic, far []float32)
	// LogFunc: log internal miniaudio (opsional, default: buang ke /dev/null
	// semantik — dicetak ke Stderr kalau diisi, biar caller yg pilih).
	LogFunc func(msg string)
}

// DuplexStream membungkus device malgo full-duplex + hopBuffer. Pemanggil
// menyediakan sumber audio playback via channel/queue-nya sendiri lewat
// SetPlaybackSource (talkmode/speaker.go akan mengisi queue TTS di sana) —
// device.go sendiri TIDAK tahu soal TTS/giliran bicara, murni I/O.
type DuplexStream struct {
	cfg     DuplexConfig
	ctx     *malgo.AllocatedContext
	device  *malgo.Device
	hopBuf  *hopBuffer
	pullPCM func(n int) []float32 // sumber sample utk dikirim ke speaker
}

// NewDuplexStream menyiapkan (belum Start) device audio full-duplex.
// pullPCM dipanggil tiap callback butuh sample baru utk speaker — HARUS
// selalu mengembalikan persis n sample (silence/nol kalau tidak ada audio
// utk diputar saat ini; caller — talkmode/speaker.go — yg mengatur queue).
func NewDuplexStream(cfg DuplexConfig, pullPCM func(n int) []float32) (*DuplexStream, error) {
	if cfg.HopSize <= 0 {
		return nil, fmt.Errorf("audioio: HopSize harus > 0")
	}
	if cfg.OnHop == nil {
		return nil, fmt.Errorf("audioio: OnHop wajib diisi")
	}
	if pullPCM == nil {
		return nil, fmt.Errorf("audioio: pullPCM wajib diisi")
	}

	logFn := cfg.LogFunc
	if logFn == nil {
		logFn = func(string) {} // default: diam
	}
	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, func(msg string) {
		logFn("miniaudio: " + msg)
	})
	if err != nil {
		return nil, fmt.Errorf("malgo.InitContext: %w", err)
	}

	ds := &DuplexStream{cfg: cfg, ctx: ctx, pullPCM: pullPCM}
	ds.hopBuf = newHopBuffer(cfg.HopSize, cfg.OnHop)

	deviceConfig := malgo.DefaultDeviceConfig(malgo.Duplex)
	deviceConfig.Capture.Format = malgo.FormatF32
	deviceConfig.Capture.Channels = 1
	deviceConfig.Playback.Format = malgo.FormatF32
	deviceConfig.Playback.Channels = 1
	deviceConfig.SampleRate = uint32(cfg.SampleRate)

	device, err := malgo.InitDevice(ctx.Context, deviceConfig, malgo.DeviceCallbacks{
		Data: ds.onData,
	})
	if err != nil {
		_ = ctx.Uninit()
		ctx.Free()
		return nil, fmt.Errorf("malgo.InitDevice: %w", err)
	}
	ds.device = device
	return ds, nil
}

// onData: callback duplex miniaudio. Ambil sample dari pullPCM utk speaker,
// catat sample capture, umpankan keduanya ke hopBuffer (yg memanggil OnHop
// tiap persis HopSize sample terkumpul).
func (ds *DuplexStream) onData(pOutput, pInput []byte, framecount uint32) {
	n := int(framecount)

	toPlay := ds.pullPCM(n)
	f32ToBytes(toPlay, pOutput)

	captured := bytesToF32(pInput)
	ds.hopBuf.Feed(captured, toPlay)
}

// Start memulai device (capture+playback aktif).
func (ds *DuplexStream) Start() error {
	return ds.device.Start()
}

// Stop menghentikan device (bisa Start lagi setelahnya).
func (ds *DuplexStream) Stop() error {
	return ds.device.Stop()
}

// Close melepas device + context sepenuhnya (tidak bisa dipakai lagi).
func (ds *DuplexStream) Close() {
	ds.device.Uninit()
	_ = ds.ctx.Uninit()
	ds.ctx.Free()
}

func f32ToBytes(in []float32, out []byte) {
	for i, v := range in {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(v))
	}
}

func bytesToF32(b []byte) []float32 {
	n := len(b) / 4
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

// StderrLogger: helper LogFunc yang mencetak ke stderr, dipakai command
// debug/smoke-test (bukan default produksi talk-mode yg biasanya diam).
func StderrLogger(msg string) {
	fmt.Fprintln(os.Stderr, msg)
}
