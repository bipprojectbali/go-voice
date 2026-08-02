# go-voice

CLI Go single-binary untuk percakapan suara full-duplex: STT (speech-to-text)
+ TTS (text-to-speech), dengan AEC neural (DTLN-via-ONNX) supaya mic tetap
bisa mendengar user sambil speaker memutar balasan TTS — tanpa headphone,
tanpa mendengar suaranya sendiri.

**Status: M0-M4 selesai (semua komponen inti bekerja).** Verifikasi manual:
`go-voice talk` berhasil memuat semua model (AEC+VAD+STT+TTS) dan menjalankan
sesi full-duplex tanpa crash. **Belum diverifikasi**: kualitas subjektif
percakapan nyata via mic+speaker (baru diverifikasi loading+wiring, bukan
uji suara sungguhan menyeluruh) — lihat bagian "Yang belum diverifikasi".

## Kenapa proyek ini ada

Repo terpisah dari [`tts-go`](../tts-go) (engine TTS Supertonic yang sudah
matang) — `go-voice` tidak mengimpor `tts-go`, supaya `tts-go` tetap bersih
untuk dipakai project lain, dan `go-voice` bisa fokus mengejar mode
percakapan real-time tanpa membebani `tts-go` dengan dependency audio I/O
duplex + AEC yang jauh lebih berat.

Sebelum repo ini dibuat, sudah dilakukan riset panjang (branch `spike/aec-poc`
di `tts-go`) untuk membuktikan echo TTS-dari-speaker bisa dihilangkan dari
input mic — jawabannya: **WebRTC AEC3 native Go tidak cukup** (12.57dB
reduksi), tapi **DTLN-aec (neural network) dikonversi dari TFLite ke ONNX dan
di-port penuh ke Go** memberi hasil jauh lebih baik (-31dB pada uji live
nyata, termasuk saat user bicara bersamaan/double-talk).

## Arsitektur

- **`aec/`** — DTLN-aec via ONNX (native Go, `onnxruntime_go`), tervalidasi
  numerik & live (-31dB reduksi echo).
- **`audioio/`** — capture mic + playback speaker bersamaan (`malgo`, duplex),
  `NewDuplexStream` reusable dgn carry-over buffer logic (hop AEC tetap benar
  meski framecount callback OS tidak selaras).
- **`stt/`** — Whisper fine-tune Indonesia (`cahya/whisper-medium-id`, ONNX),
  mel spectrogram + tokenizer BPE custom (bukan `tiktoken-go`, lihat
  `stt/tokenizer.go`) + decode loop tanpa KV-cache (model ini
  `use_cache: false`) — semua diverifikasi numerik exact-match vs Python.
- **`vad/`** — Silero VAD (deteksi speech start/stop) + `BargeInDetector`
  (deteksi user menyela AI, pasca-AEC, dgn far-end guard WAJIB aktif).
- **`tts/`** — engine Supertonic (adaptasi dari `tts-go`, 4 sesi ONNX).
- **`normalize/`** — normalisasi teks Indonesia (copy verbatim dari `tts-go`).
- **`talkmode/`** — orkestrasi giliran bicara: `Speaker` (antrian playback +
  generation counter anti-race, port dari bug-fix nyata `talk.py`),
  `Session` (wiring goroutine audio-callback + orchestration-loop), `RunTurn`
  (STT→LLMHook→TTS satu giliran).
- **`llmhook/`** — satu titik ekstensi (`Hook` — fungsi sinkron) untuk
  disambungkan ke LLM proxy eksternal. **v1 mode `talk` belum menerima LLM
  hook via CLI** (`Turn.LLM` di-set `nil` = mode echo, transkrip diucapkan
  ulang) — menyambungkan hook custom saat ini perlu memanggil
  `talkmode.NewSession` langsung dari kode Go, bukan lewat flag CLI.

## Build & test

```bash
go build -o go-voice .
go test ./...          # unit test murni, offline & cepat (skip yg butuh model asli)
```

Test yang butuh model ONNX asli (env-gated, tidak jalan default):
```bash
GOVOICE_ONNXRUNTIME_LIB=<path libonnxruntime.dylib> \
GOVOICE_SILERO_VAD_ONNX=<path silero_vad.onnx> \
  go test ./vad/... -v
```

Lihat `Makefile` untuk target lengkap (`make check` = fmt+vet+test).

## Menjalankan `go-voice talk`

```bash
go-voice talk --voice M1 --lang id
```

Model di-resolve otomatis (cache→download→verify) KECUALI DTLN (belum ada
hosting publik — lihat bawah). Flag `--*-dir` override lokasi manual:

```bash
go-voice talk \
  --dtln-dir <folder berisi dtln_aec_256_{1,2}.onnx> \
  --whisper-model-dir <folder model Whisper> \
  --whisper-tokenizer-dir <folder tokenizer Whisper> \
  --tts-model-dir <folder model TTS Supertonic> \
  --vad-dir <folder silero_vad.onnx>
```

**Butuh mic & speaker sungguhan — jalankan langsung di terminal**, bukan
lewat automation/background.

## Konfigurasi

```bash
go-voice config                               # tampilkan settings efektif
go-voice set-url --dtln <url>                 # DTLN belum ada hosting default,
                                               # wajib diisi manual (lihat
                                               # tts-go/spike/aec-poc/cmd/dtln-probe
                                               # utk cara generate model .onnx-nya)
go-voice set-url --whisper-model <url>
go-voice set-url --whisper-tokenizer <url>
go-voice set-url --vad <url>
go-voice set-url --tts-model <url>
go-voice set cache-dir <path>                  # pindah lokasi cache
```

Precedence: flag > env > `~/.config/go-voice/settings.json` > default.

## Command lain (debug/testing)

```bash
go-voice stt rekaman.wav      # transkripsi batch (tanpa full-duplex)
```

## Yang belum diverifikasi (dicatat jujur, bukan diklaim selesai)

- **Kualitas percakapan nyata via mic+speaker** — sudah diverifikasi model
  bisa dimuat + Session berjalan tanpa crash 12+ detik (log bersih, tanpa
  error), TAPI belum ada sesi percakapan manusia lengkap yang dinilai
  kualitasnya (transkrip akurat? balasan TTS jernih? barge-in benar-benar
  responsif?).
- **LLM hook belum ada implementasi default** — cuma interface
  (`llmhook.Hook`), belum ada contoh HTTP client siap pakai ke proxy
  eksternal (qwen-proxy/claude-proxy). Command `talk` juga belum punya flag
  `--llm-endpoint` yang berfungsi — hook harus di-wire manual via kode Go.
- **Model DTLN tanpa hosting publik permanen** — hasil konversi manual
  (TFLite→ONNX via `tf2onnx`), user wajib regenerasi sendiri atau host di
  mirror pribadi (lihat `tts-go/spike/aec-poc/cmd/dtln-probe/README.md`).
- **Audio >30 detik per giliran** — `stt/` v1 memotong di 30 detik pertama
  (window native Whisper), tanpa sliding-window (lihat `stt/chunk.go`) —
  cukup untuk giliran percakapan pendek, bukan transkripsi panjang.
