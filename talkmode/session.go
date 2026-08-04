package talkmode

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go-voice/aec"
	"go-voice/audioio"
	"go-voice/llmhook"
	"go-voice/vad"
)

// SessionConfig: parameter Session (audio I/O + AEC + VAD + turn deps).
type SessionConfig struct {
	AEC            *aec.AEC
	VAD            *vad.Detector        // VAD deteksi speech-start/stop (giliran user bicara)
	BargeIn        *vad.BargeInDetector // barge-in pasca-AEC (giliran AI sedang bicara)
	Turn           TurnDeps
	DuckGain       float32                          // skala playback saat status Speaking, DEFAULT 0.5 (lihat talk.py DUCK_GAIN — nilai empiris, jangan ubah tanpa data)
	MuteTailDur    time.Duration                    // ekor gema setelah speaker benar2 diam sebelum status kembali ke Idle, DEFAULT 400ms (lihat talk.py MUTE_TAIL)
	SpeechHangover time.Duration                    // jeda hening MINIMUM sebelum ucapan user dianggap selesai, DEFAULT 160ms (lihat const SpeechHangover)
	ListenTimeout  time.Duration                    // batas Listening pasca-barge-in tanpa ucapan susulan sebelum kembali Idle, DEFAULT 4s (lihat const DefaultListenTimeout)
	OnLog          func(format string, args ...any) // opsional, default: diam
}

// DefaultDuckGain & DefaultMuteTail: nilai empiris dari talk.py (jangan
// tuning ulang dari nol — lihat komentar talk.py DUCK_GAIN/MUTE_TAIL).
const (
	DefaultDuckGain = 0.5
	DefaultMuteTail = 400 * time.Millisecond

	// SpeechHangover: jeda hening MINIMUM (di sinyal pasca-AEC, ambang
	// vadThreshold=0.5) sebelum ucapan user dianggap SELESAI dan dikirim ke
	// orchestration-loop -- bug nyata yg diperbaiki (bukan tuning kosmetik):
	// tanpa hangover, jeda alami SATU chunk (32ms, mis. koma/napas/konsonan
	// lemah di tengah kalimat) memotong satu kalimat jadi beberapa giliran
	// independen, LLM menerima fragmen tanpa konteks gabungan -> jawaban
	// melenceng. Dibuktikan konkret: kalimat uji "Kalau kamu bisa
	// mendengarku, tolong balas ya." (teks diketahui persis, disintesis via
	// TTS project ini sendiri) terpecah VAD jadi 2 segmen pd jeda koma,
	// ditranskripsi terpisah jadi 2 fragmen independen -- STT-nya SENDIRI
	// akurat (tidak ada kata salah), akar masalah murni di titik potong VAD.
	//
	// Nilai 160ms (BUKAN 600ms spt versi pertama fix ini) — DIUKUR LANGSUNG
	// dari data project sendiri: jeda koma sesungguhnya pd kalimat uji di
	// atas, lewat pipeline Silero VAD produksi yg SAMA persis, adalah 5
	// chunk hening berturut = 160.0ms (bukan tebakan/port dari repo lain
	// begitu saja — riset komparatif thd project voice-agent lain
	// (full-duplex-voice-agent) kebetulan memakai angka yg SAMA "160ms VAD
	// gap tolerance", TAPI keputusan akhir dipakai krn cocok dgn pengukuran
	// data sendiri, bukan krn repo lain pakai angka itu). 600ms (nilai
	// pertama, port kasar dari FarHoldoff v1 barge-in yg konteksnya beda)
	// TERBUKTI terlalu konservatif -- menambah delay respons AI jauh lebih
	// dari yg diperlukan utk sekadar menoleransi jeda koma wajar.
	SpeechHangover = 160 * time.Millisecond

	// DefaultListenTimeout: batas Listening pasca-barge-in (lihat
	// handleBargeIn di hop.go) TANPA ucapan susulan sebelum kembali ke Idle
	// scr paksa -- mitigasi kasus tepi false-trigger barge-in (RMS energy
	// guard, lihat vad/bargein.go's FarEnergyRatio/MicNoiseMargin, NILAI
	// AWAL blm final) yg TIDAK diikuti ucapan sungguhan: tanpa timeout ini,
	// sesi menggantung selamanya di Listening (evaluateSpeechGate tidak
	// pernah dipanggil dgn prob>=threshold, speechEvents tidak pernah
	// terisi). Pola "drop turn kalau tidak ada yg diucapkan" -- port
	// konsep dari riset pembanding (telnyx-onset's stop sequence: "drop
	// the turn entirely if nothing was spoken"), TAPI nilai 4 detik murni
	// estimasi akal sehat (cukup lama utk user mulai bicara stlh menyela,
	// cukup pendek utk tidak terasa "macet") -- BUKAN diukur empiris spt
	// SpeechHangover, WAJIB dituning ulang stlh uji nyata kalau ternyata
	// kepanjangan/kependekan.
	DefaultListenTimeout = 4 * time.Second
)

// Session mengorkestrasi satu sesi percakapan full-duplex: thread real-time
// audio (via audioio.DuplexStream, callback onHop) HANYA menyalin hop
// mic/far ke channel hopEvents; hopWorker goroutine (terkunci OS thread)
// mem-feed AEC+VAD+BargeIn dari channel itu (lihat hop.go); orchestration-
// loop goroutine menjalankan RunTurn saat VAD mendeteksi user selesai
// bicara (lihat orchestration.go). Idiom Go (channel event) menggantikan 3
// "task" asyncio talk.py (mic-loop/speaker-loop/orchestration-loop) —
// speaker-loop MELEBUR ke dalam callback audioio (Speaker.Pull dipanggil
// langsung sbg pullPCM). TIGA goroutine eksplisit: hopWorker +
// orchestration-loop (audio callback sendiri bukan goroutine kita, tapi
// thread real-time miliknya sendiri) — pemisahan hopWorker dari thread
// real-time WAJIB, lihat komentar onHop di hop.go & NASEHAT.md: menjalankan
// AEC/VAD/BargeIn (panggilan cgo ke ONNX + alokasi heap) LANGSUNG di thread
// callback CoreAudio menyebabkan heap corruption intermiten (crash nyata,
// ditemukan lewat uji coba mic+speaker sungguhan).
type Session struct {
	cfg     SessionConfig
	stream  *audioio.DuplexStream
	speaker *Speaker
	history []llmhook.ChatMessage

	mu    sync.Mutex
	state TurnState

	speechEvents chan []float32 // audio ucapan user (lengkap, dipotong VAD) -> orchestration-loop
	speechBuf    []float32      // akumulasi audio user SELAMA status Listening
	speechActive bool
	// silenceSince: kapan prob VAD terakhir kali turun di bawah vadThreshold
	// SELAMA speechActive -- zero value (time.Time{}) berarti belum ada
	// keheningan berjalan (speech masih aktif tanpa jeda). Dipakai
	// evaluateSpeechGate (hop.go) utk hangover (lihat SpeechHangover) --
	// holdoff berbasis waktu, pola sama dgn vad.BargeInDetector v1 (holdoff
	// far-end, sudah diganti RMS real-time di v2 -- lihat vad/bargein.go,
	// konsep timer-nya tetap relevan di sini krn kebutuhannya beda: hangover
	// speech-stop TIDAK bisa diganti RMS krn ucapan manusia sendiri yg
	// dievaluasi, bukan far-end/echo).
	silenceSince time.Time
	// listenSince: kapan Session masuk state Listening TERAKHIR KALI via
	// handleBargeIn (BUKAN via speech-start normal) -- zero value berarti
	// TIDAK sedang dlm periode tunggu pasca-barge-in. Dipakai processHop
	// (hop.go) utk ListenTimeout -- lihat komentar DefaultListenTimeout.
	listenSince time.Time

	// vadPending: akumulasi hop AEC (aec.BlockShift=128 sample) sampai cukup
	// vad.ChunkSize=512 sample utk dikirim ke VAD.Process — DUA GRANULARITY
	// BEDA (AEC 8ms vs VAD 32ms) yg wajib disatukan di sini, krn
	// vad.Detector.Process (BEDA dari vad.BargeInDetector.Feed yg sudah
	// buffering internal sendiri) mewajibkan persis ChunkSize per panggilan.
	vadPending []float32

	// hopEvents: hop mic/far MENTAH (belum di-AEC) dari thread real-time
	// CoreAudio -> hopWorker goroutine. WAJIB ada — lihat komentar onHop di
	// hop.go: thread callback audio TIDAK BOLEH mengerjakan AEC/VAD/BargeIn
	// (2-4 panggilan cgo ke ONNX + alokasi heap per hop) secara langsung,
	// itu penyebab heap corruption intermiten (NASEHAT.md, diverifikasi
	// lewat isolasi: cmd/aec-smoke yg bebannya lebih ringan jauh lebih
	// stabil). Buffer kecil menyerap jitter; penuh -> hop TERLAMA dibuang
	// (drop oldest, bukan reject newest) supaya worker selalu mengejar
	// audio TERBARU, bukan antrian basi yg makin lama makin telat.
	hopEvents chan hopPair
	hopDone   chan struct{} // ditutup saat hopWorker keluar (mirror pola `done`/orchestrationLoop)

	cancel context.CancelFunc
	done   chan struct{}
}

// hopPair: satu hop mic+far, SALINAN independen (bukan slice yg berbagi
// backing array dgn buffer internal hopBuffer -- lihat catatan
// audioio/hopbuffer.go: slice yg dikirim ke OnHop tidak boleh disimpan
// melampaui durasi panggilan, jadi onHop WAJIB copy sebelum kirim ke channel).
type hopPair struct {
	mic, far []float32
}

// NewSession menyiapkan audio I/O duplex + wiring internal (BELUM Start).
func NewSession(cfg SessionConfig) (*Session, error) {
	if cfg.DuckGain == 0 {
		cfg.DuckGain = DefaultDuckGain
	}
	if cfg.MuteTailDur == 0 {
		cfg.MuteTailDur = DefaultMuteTail
	}
	if cfg.SpeechHangover == 0 {
		cfg.SpeechHangover = SpeechHangover
	}
	if cfg.ListenTimeout == 0 {
		cfg.ListenTimeout = DefaultListenTimeout
	}
	if cfg.OnLog == nil {
		cfg.OnLog = func(string, ...any) {}
	}

	s := &Session{
		cfg:          cfg,
		speaker:      NewSpeaker(),
		speechEvents: make(chan []float32, 4),
		hopEvents:    make(chan hopPair, 8), // ~64ms @ hop 8ms — cukup menyerap jitter tanpa membiarkan antrian basi
		done:         make(chan struct{}),
		hopDone:      make(chan struct{}),
	}

	stream, err := audioio.NewDuplexStream(audioio.DuplexConfig{
		SampleRate: aec.SampleRate, // 16000, sama dgn vad.SampleRate & stt.SampleRate
		HopSize:    aec.BlockShift, // 128 sample/8ms — AEC yg menentukan granularity hop
		OnHop:      s.onHop,
	}, s.speaker.Pull)
	if err != nil {
		return nil, fmt.Errorf("NewDuplexStream: %w", err)
	}
	s.stream = stream
	return s, nil
}

// Start memulai audio I/O + hopWorker + orchestration-loop. ctx dipakai utk
// cancellation bersih (mis. Ctrl+C) — dibagikan ke llmhook.Hook lewat RunTurn.
func (s *Session) Start(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel

	if err := s.stream.Start(); err != nil {
		cancel()
		return fmt.Errorf("stream.Start: %w", err)
	}

	go s.hopWorker(runCtx)
	go s.orchestrationLoop(runCtx)
	return nil
}

// Stop menghentikan audio I/O + hopWorker + orchestration-loop, membebaskan
// semua resource.
func (s *Session) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	_ = s.stream.Stop()
	s.stream.Close()
	<-s.hopDone
	<-s.done
}

func (s *Session) getState() TurnState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *Session) setState(st TurnState) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
}
