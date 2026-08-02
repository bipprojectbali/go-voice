# CLAUDE.md

Panduan untuk Claude Code (claude.ai/code) saat bekerja di repo ini.

## Apa ini

`go-voice` adalah CLI Go single-binary untuk percakapan suara **full-duplex**:
STT (Whisper Indonesia) + TTS (Supertonic) + AEC neural (DTLN-via-ONNX) +
VAD/barge-in (Silero), semuanya native Go tanpa proses eksternal. Mic tetap
mendengarkan sambil speaker memutar balasan TTS — tanpa headphone, tanpa
mendengar suaranya sendiri secara loop.

**Repo TERPISAH TOTAL dari `tts-go`** (sejajar, `../tts-go`). Tidak ada
dependency import antar keduanya — kode yang relevan (engine TTS, resolver,
AEC) di-**copy**, bukan di-share sebagai library. Ini keputusan sadar user:
"go-voice berdiri sendiri total, tts-go tetap bersih untuk project lain."
Jangan usulkan mengubah ini jadi go.mod replace/import lintas-repo.

## Status saat ini (per commit `b7a5477`, branch `feature/m0-skeleton`)

**Semua 5 milestone (M0-M4) sudah selesai secara kode**, ~150 test lulus,
`go vet`/`gofmt` bersih. **Belum di-merge ke `main`, belum di-push.** Baca
riwayat commit (`git log --oneline`) untuk kronologi lengkap — tiap commit
message berisi detail teknis & bug yang ditemukan/diperbaiki di tahap itu,
jangan diringkas ulang tanpa membaca aslinya dulu.

### Yang SUDAH diverifikasi (bukti konkret, bukan asumsi)

- **AEC** (`aec/`): copy dari `tts-go/spike/aec-poc/dtlnaec` — sudah
  tervalidasi numerik (diff <1e-3 vs numpy) DAN live (-31dB reduksi echo,
  termasuk double-talk, diuji dgn mic+speaker sungguhan sebelum repo ini ada).
- **STT** (`stt/`): mel spectrogram **exact-match Python (diff 0.000000)**,
  tokenizer BPE custom **exact-match Python** (5 fixture kalimat, termasuk
  spasi-ganda/tab/simbol/kata-majemuk), transkrip 3 sample TTS **persis
  sesuai teks asli** (voice M1/F2/F3, 1.5-6.5 detik).
- **VAD** (`vad/`): `Detector.Process` **exact-match Python (diff 0.000000)**,
  state RNN dibawa antar-chunk terverifikasi benar.
- **Talk-mode** (`talkmode/`): `go-voice talk` dijalankan dgn SEMUA model
  asli (DTLN+Whisper+TTS+VAD) — load semua model sukses, `Session.Start()`
  berjalan bersih 12 detik tanpa error, berhenti rapi via SIGTERM.

### Yang BELUM diverifikasi (JANGAN klaim selesai tanpa mengecek ulang)

1. **Kualitas percakapan nyata via mic+speaker sungguhan** — talk-mode baru
   diverifikasi "tidak crash, model termuat semua", BUKAN diverifikasi
   kualitas subjektif (transkrip akurat di kondisi nyata? balasan TTS
   jernih? barge-in benar-benar responsif saat dites manusia beneran?).
   Ini prioritas #1 kalau lanjut sesi baru.
2. **LLM hook belum ada implementasi default** — `llmhook.Hook` cuma
   interface, `Turn.LLM` di-set `nil` di `cmd_talk.go` (mode echo:
   transkrip diucapkan ulang). Command `talk` BELUM punya flag
   `--llm-endpoint` yang berfungsi — user sudah punya infrastruktur proxy
   sendiri (qwen-proxy/claude-proxy) di project lain (`wibu-agent`), belum
   disambungkan ke sini.
3. **Model DTLN tanpa hosting publik permanen** — hasil konversi manual
   (TFLite→ONNX via `tf2onnx`), settings.json punya `dtlnUrlBase` KOSONG by
   design (lihat `resolve/dtln.go`) — user wajib `set-url --dtln <url>`
   manual atau pakai `--dtln-dir` tiap kali sampai model itu di-host di
   suatu tempat permanen.
4. **Audio >30 detik per giliran** — `stt/chunk.go` sengaja TIDAK
   implementasi sliding-window, cuma window native Whisper 30s. Cukup utk
   giliran percakapan pendek (target utama), bukan transkripsi panjang.

## Struktur

```
go-voice/
├── main.go, cmd_root.go, cmd_talk.go, cmd_stt.go, commands.go, flags.go, ui.go
├── config.go              # Settings ~/.config/go-voice/settings.json
├── resolve/                # generic Ensure() + resolver per-aset (dtln/whisper/vad/tts/lib)
├── wav/                    # helper baca/tulis/resample WAV
├── audioio/                # NewDuplexStream (malgo, mic+speaker bersamaan)
├── aec/                    # DTLN-aec via ONNX (copy dari tts-go/spike/aec-poc)
├── vad/                    # Silero VAD + BargeInDetector
├── stt/                    # Whisper Indonesia: mel + tokenizer + engine + decode
├── tts/                    # Supertonic (copy+export dari tts-go)
├── normalize/               # normalisasi teks id (copy verbatim dari tts-go)
├── llmhook/                # interface Hook (belum ada implementasi)
├── talkmode/                # Speaker, Session, RunTurn — orkestrasi giliran
└── cmd/{aec-smoke,stt-poc,vad-smoke}/  # tool debug/verifikasi manual, BUKAN produksi
```

## Pola arsitektur penting yang WAJIB dipahami sebelum ubah kode

1. **Precedence config**: flag > env > settings.json > default embedded —
   sama persis pola `tts-go`. Trust-on-first-download: ganti URL via
   `set-url` mengosongkan hash, verifikasi ulang di download berikutnya.

2. **Dua granularity audio berbeda yang HARUS disatukan manual**: AEC
   beroperasi per `aec.BlockShift` (128 sample/8ms), VAD per `vad.ChunkSize`
   (512 sample/32ms) — rasio 4:1 pas, tapi `vad.Detector.Process` MEWAJIBKAN
   ukuran chunk persis. `talkmode/session.go`'s `vadPending` buffer
   menangani ini — JANGAN panggil `VAD.Process` langsung dari hop AEC tanpa
   buffer ini (bug nyata yang pernah terjadi & diperbaiki, lihat commit M4).

3. **State machine giliran mengikuti PLAYBACK NYATA, bukan sinyal "sudah
   di-generate"**: `Session.processTurn` set status `Speaking` lalu
   `waitPlaybackDone` — HARUS menunggu `Speaker.Busy()==false` + `MuteTailDur`
   ekor, BUKAN langsung Idle setelah TTS selesai di-synthesize. Ini port
   temuan penting dari `talk.py` (project referensi): `response.done` server
   dan "speaker selesai memutar" bisa beda beberapa detik.

4. **Speaker.Flush() SENGAJA tidak return value** — ada test compile-time
   (`TestSpeaker_flushDoesNotReturnValue`, pakai `reflect.TypeOf().NumOut()`)
   yang GAGAL COMPILE kalau seseorang menambah return value. Ini port
   bug-fix nyata dari `talk.py`: versi lama Python mengembalikan generation
   baru dari `flush()`, pemanggil salah menyimpannya, membuat barge-in
   matematis mustahil bekerja. Jangan "perbaiki" test ini kalau terlihat aneh
   — itu sengaja begitu.

5. **Ducking diterapkan SETELAH deteksi `LastPullHadSound`, bukan sebelum**
   (`talkmode/speaker.go` `Pull()`) — supaya `MuteTail`/`waitPlaybackDone`
   tetap mendeteksi "ada audio TTS asli" independen dari kecilnya nilai
   `DuckGain`.

6. **Decoder Whisper TANPA KV-cache** (`stt/decode.go`) — model
   `asmud/cahya-whisper-medium-onnx` punya `"use_cache": false` di
   config-nya (dikonfirmasi langsung dari file config, bukan diasumsikan).
   Tiap step decode me-re-run SELURUH token sequence, bukan cuma token
   terakhir + past state. O(n²), tapi diterima untuk balasan percakapan
   pendek. Jangan coba optimasi ke KV-cache tanpa re-export model.

7. **Tokenizer BPE custom, bukan library pihak ketiga** (`stt/tokenizer.go`)
   — `tiktoken-go/tokenizer` TIDAK punya API load vocab/merges custom. Split
   pattern GPT-2 asli pakai negative lookahead `(?!\S)` yang TIDAK didukung
   Go `regexp` (RE2) — `gpt2PreSplit()` di `tokenizer.go` adalah scanner
   manual yang mereplikasi semantik itu, diverifikasi exact-match vs Python
   `regex` module (yang support lookahead). Jangan ganti ke `regexp` biasa
   berharap hasilnya sama.

## Verifikasi sebelum klaim "selesai"

Pola project ini (dan `tts-go`): jangan asumsikan angka/nama tensor/format
dari dokumentasi atau riset web — **verifikasi langsung** (baca `onnx.load()`
graph, generate fixture Python, bandingkan numerik). Beberapa bug fatal di
sesi sebelumnya (frame count 3001 vs 3000, shape scalar `sr` ditolak Go,
BargeInDetector nil-panic, mismatch granularity AEC/VAD) semuanya ketemu
justru lewat verifikasi langsung ini, bukan lewat baca kode doang. Kalau
menyentuh `stt/`, `vad/`, atau `aec/`, pertahankan kebiasaan ini — tulis
fixture test dulu sebelum percaya implementasi baru.

## Build, test, run

```bash
go build -o go-voice .
go test ./...                        # unit test murni, offline & cepat

# Test yg butuh model ONNX asli (env-gated, tidak jalan default):
GOVOICE_ONNXRUNTIME_LIB=<path libonnxruntime.dylib> \
GOVOICE_SILERO_VAD_ONNX=<path silero_vad.onnx> \
  go test ./vad/... -v

go-voice talk --voice M1 --lang id   # mode utama, butuh mic+speaker nyata
go-voice stt rekaman.wav              # transkripsi batch (debug)
```

Model TIDAK di-commit (lihat `.gitignore`) — cara regenerasi DTLN ada di
`tts-go/spike/aec-poc/cmd/dtln-probe/README.md`; Whisper/VAD/TTS punya
default URL resmi (resolve otomatis via `go-voice talk`/`stt`).

## Langkah logis berikutnya (kalau lanjut dari sini)

1. Uji kualitas percakapan nyata via mic+speaker (item belum-terverifikasi
   #1 di atas) — ini yang paling substansial untuk divalidasi.
2. Implementasi default LLM hook (HTTP client ke qwen-proxy/claude-proxy)
   + flag `--llm-endpoint` di `cmd_talk.go`.
3. Setelah kualitas nyata terverifikasi baik: pertimbangkan merge
   `feature/m0-skeleton` ke `main` (branch wajib untuk fitur baru, tunggu
   konfirmasi eksplisit user sebelum merge — sesuai aturan global).
