# go-voice

CLI Go single-binary untuk percakapan suara full-duplex: STT (speech-to-text)
+ TTS (text-to-speech), dengan AEC neural (DTLN-via-ONNX) supaya mic tetap
bisa mendengar user sambil speaker memutar balasan TTS — tanpa headphone,
tanpa mendengar suaranya sendiri.

**Status: dalam pengembangan (M0 — skeleton/resolver/config).** Belum ada
mode `talk` yang berfungsi.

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
  numerik & live.
- **`audioio/`** — capture mic + playback speaker bersamaan (`malgo`, duplex).
- **`stt/`** — Whisper fine-tune Indonesia (`cahya/whisper-medium-id`, ONNX),
  decode loop custom (model ini tanpa KV-cache), tokenizer BPE custom loader.
- **`vad/`** — Silero VAD + deteksi barge-in pasca-AEC.
- **`tts/`** — engine Supertonic (adaptasi dari `tts-go`).
- **`talkmode/`** — orkestrasi giliran bicara (state machine, generation
  counter anti-race, ducking).
- **`llmhook/`** — satu titik ekstensi (`LLMHook` — fungsi sinkron) untuk
  disambungkan ke LLM proxy eksternal (tidak ada LLM di dalam `go-voice`).

## Build & test

```bash
go build -o go-voice .
go test ./...          # unit test murni, offline & cepat
```

Lihat `Makefile` untuk target lengkap (`make check` = fmt+vet+test).

## Konfigurasi

```bash
go-voice config                              # tampilkan settings efektif
go-voice set-url --dtln <url>                # DTLN belum ada hosting default,
                                              # wajib diisi manual (lihat
                                              # tts-go/spike/aec-poc/cmd/dtln-probe
                                              # utk cara generate model .onnx-nya)
go-voice set cache-dir <path>                 # pindah lokasi cache
```

Precedence: flag > env > `~/.config/go-voice/settings.json` > default.
