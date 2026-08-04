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

## Status saat ini (branch `feature/m0-skeleton`, setelah sesi verifikasi
mic+speaker sungguhan pasca-M4)

**Semua 5 milestone (M0-M4) selesai secara kode.** Talk-mode SUDAH diuji
percakapan nyata via mic+speaker sungguhan (bukan cuma "load model, tidak
crash" spt sebelumnya) — 5 bug nyata ditemukan & diperbaiki lewat uji coba
berulang, bukan lewat baca kode saja. **Belum di-merge ke `main`, belum
di-push.** Baca riwayat commit (`git log --oneline`) utk kronologi lengkap.

### Bug nyata ditemukan & diperbaiki lewat uji coba mic+speaker sungguhan

Kelima bug ini SEMUA baru ketahuan setelah percakapan nyata dicoba — tidak
satu pun kelihatan dari baca kode atau test unit sebelumnya. Pola yang
berulang: uji nyata itu wajib, bukan opsional, sebelum klaim "selesai".

1. **Heap corruption/crash acak** (`malloc: Incorrect checksum for freed
   object`, `objc autorelease pool corrupted`, `SIGABRT` di ONNX Runtime) —
   akar: `onHop` (callback audio REAL-TIME CoreAudio, kontrak "jangan
   alokasi/blocking di situ") memanggil `AEC.Process`+`VAD.Process`+
   `BargeIn.Feed` LANGSUNG (2-4 panggilan cgo ke ONNX + alokasi heap per
   8ms). Fix: `talkmode/session.go` — `onHop` sekarang HANYA copy hop
   mic/far ke channel `hopEvents` (buffer 8, drop-oldest+log kalau penuh);
   `hopWorker` goroutine terpisah (dikunci `runtime.LockOSThread()`)
   mengerjakan AEC→VAD→BargeIn dari channel itu.
2. **VAD nyaris tidak pernah trigger** (`prob≈0.001` bahkan pd ucapan
   jelas) — akar: model Silero VAD **v5** (dikonfirmasi via hash file =
   identik release resmi terbaru) butuh "context" 64-sample dari EKOR
   chunk sebelumnya digabung DI DEPAN tiap chunk 512-sample baru (total
   input 576 sample) — beda dari v4. Implementasi lama kirim 512 sample
   polos. Fix: `vad/silero.go` — field `context []float32` per `Detector`,
   di-update dari ekor input gabungan tiap panggilan (port persis dari
   `OnnxWrapper.__call__` resmi `snakers4/silero-vad`), di-reset di
   `Reset()`. Fixture test lama (`np.random.seed(42)` noise, TANPA
   context) diganti ucapan TTS asli — fixture lama "exact-match" itu valid
   scr matematis tapi memvalidasi calling convention yg SALAH (bug yg sama
   ada di kedua sisi Go & fixture generator-nya).
3. **Audio balasan "seperti suara monster" (lambat, pitch turun)** — akar:
   `talkmode/turn.go`'s `RunTurn` mengirim PCM hasil `TTS.Synthesize`
   (native 44100Hz, lihat `tts.json` `ae.sample_rate`) LANGSUNG ke
   `Speaker.Feed` tanpa resample, padahal device audio duplex berjalan di
   `aec.SampleRate` (16000). Fix: resample eksplisit di `RunTurn` sebelum
   `Speaker.Feed`.
4. **Audio balasan "muffled/underwater"** — akar: resample di atas
   (`wav.ResampleLinear`) memakai interpolasi linear murni, TANPA
   anti-aliasing filter — untuk DOWNSAMPLE (44.1k→16k) itu menghasilkan
   distorsi "muffled" (dikonfirmasi lewat riset: kernel interpolasi linear
   berperilaku sbg low-pass filter kasar, roll-off lambat, attenuasi
   stopband lemah — istilah DSP utk gejala persis yg dilaporkan). Fix:
   `wav.ResampleHQ` (baru, `wav/resample.go`) — low-pass FIR windowed-sinc
   (Hamming window, 63 tap) SEBELUM decimation, dipakai KHUSUS utk audio
   yg akan didengar manusia (playback TTS). `wav.ResampleLinear` TETAP
   dipakai apa adanya di jalur STT/AEC (feature extraction, sudah
   tervalidasi exact-match numerik Python, JANGAN diganti tanpa verifikasi
   ulang).
5. **CPU >200% idle, laptop panas** — akar: default ONNX Runtime
   men-spin-wait (busy-loop) thread pool tiap session SEBELUM idle, demi
   latensi wake-up lebih rendah — dgn 11 session ONNX aktif (AEC 2+VAD
   1+BargeIn 2+STT 2+TTS 4), totalnya menyita 2+ core penuh bahkan diam.
   Fix: `SetIntraOpNumThreads` (1 utk AEC/VAD, 2 utk STT/TTS — bukan
   default seukuran seluruh core CPU fisik) + `AddSessionConfigEntry
   ("session.intra_op.allow_spinning", "0")` di SEMUA 4 titik pembuatan
   session (`aec/dtlnaec.go`, `vad/silero.go`, `stt/engine.go`,
   `tts/synth.go`). **PENTING**: `SetIntraOpNumThreads(N)` di sini
   memberi N thread PER session, BUKAN dibagi — dgn 2 session per Engine
   (STT: encoder+decoder; TTS: 4 model), thread NYATA = N×(jml session).
   `stt/engine.go` SEMPAT dinaikkan ke 4 (speedup nyata di microbenchmark
   headless, 9.8s→5.5s) TAPI diturunkan lagi ke 2 setelah uji nyata
   mic+speaker menunjukkan itu MERUSAK kualitas audio (thread
   oversubscription thd hopWorker) — microbenchmark komponen tunggal
   TIDAK menangkap efek kontensi lintas-komponen, HARUS diuji end-to-end.

### Bug LEVEL-SISTEM yang bukan bug kode (dicatat supaya tidak ditambal lagi)

- **`HALS_OverloadMessage: exceeding io cycle budget`** (log sistem macOS,
  bukan log go-voice) — CoreAudio real-time callback melewati budget
  waktunya, terdengar sbg audio "putus-putus/rusak" SESEKALI. Dikonfirmasi
  via riset: bug level-OS yg dikenal luas di chip M-series (dilaporkan
  sampai macOS Sonoma 14.3 belum ada fix resmi Apple), dipicu **RAM usage
  sistem tinggi** — BUKAN spesifik go-voice. Diverifikasi langsung di
  mesin dev (MacBook Air M1 8GB RAM, fanless): dgn `free memory` cuma
  ~66MB (Brave+lain-lain jalan bersamaan), audio sesekali rusak; setelah
  tutup aplikasi lain (RAM lega), 6+ giliran berturut-turut jernih tanpa
  keluhan. **Mitigasi**: tutup aplikasi berat lain sebelum `go-voice talk`
  di mesin RAM kecil — BUKAN sesuatu yg bisa diperbaiki dari sisi kode
  aplikasi.

### Yang SUDAH diverifikasi (bukti konkret, bukan asumsi)

- **AEC** (`aec/`): copy dari `tts-go/spike/aec-poc/dtlnaec` — sudah
  tervalidasi numerik (diff <1e-3 vs numpy) DAN live (-31dB reduksi echo,
  termasuk double-talk, diuji dgn mic+speaker sungguhan sebelum repo ini ada).
- **STT** (`stt/`): mel spectrogram **exact-match Python (diff 0.000000)**,
  tokenizer BPE custom **exact-match Python** (5 fixture kalimat, termasuk
  spasi-ganda/tab/simbol/kata-majemuk), transkrip 3 sample TTS **persis
  sesuai teks asli** (voice M1/F2/F3, 1.5-6.5 detik).
- **VAD** (`vad/`): `Detector.Process` **exact-match Python (diff 0.000000,
  fixture pakai audio TTS asli + context buffer benar, lihat bug #2 di
  atas)**, state RNN+context dibawa antar-chunk terverifikasi benar.
- **Talk-mode** (`talkmode/`): `go-voice talk` diuji percakapan nyata
  mic+speaker berulang kali (bukan lagi cuma "load model, 12 detik tanpa
  crash") — puluhan giliran STT→TTS→playback, barge-in trigger nyata,
  transkrip akurat, audio jernih (SETELAH kelima bug di atas diperbaiki
  DAN dgn RAM sistem cukup lega, lihat catatan bug level-sistem).
- **LLM hook** (`llmhook/openai.go`): diuji nyata via mic+speaker dgn
  proxy QWEN_PROXY sungguhan — balasan AI relevan thd ucapan user (BUKAN
  lagi echo transkrip), termasuk balasan multi-kalimat yg benar diucapkan
  via TTS. Juga diuji thd CLAUDE_PROXY (model `claude-haiku-4-5-20251001`
  dkk, lihat `curl {url}/v1/models`) — **CLAUDE_PROXY berasal dari sesi/
  langganan Claude Code user** (bukan API Anthropic langsung dgn billing
  terpisah), jadi kuota/rate-limit-nya kemungkinan terikat pemakaian
  Claude Code, bukan API key Anthropic independen — relevan kalau nanti
  talk-mode dipakai berat/lama & user heran kenapa "kena limit". `resolveTalkLLM`
  (`cmd_talk.go`) meresolusi endpoint dari flag>env>settings.json>`.env`
  (QWEN_PROXY_URL sbg default terakhir),
  API key TIDAK PERNAH dipersist ke settings.json (Rule 7). Endpoint
  kosong di semua sumber = tetap mode echo, TANPA error (fallback aman).

### Yang BELUM diverifikasi (JANGAN klaim selesai tanpa mengecek ulang)

1. **Kualitas percakapan PANJANG (menit, bukan sekadar beberapa giliran)**
   — sesi verifikasi terakhir menguji puluhan giliran pendek berturut,
   BUKAN sesi panjang berkelanjutan. Delay antar giliran tetap signifikan
   (STT ~9.8 detik utk 2 detik audio, TANPA KV-cache — lihat pola #6 di
   "Pola arsitektur penting" & bug #5 di atas soal `SetIntraOpNumThreads`)
   — kalau user bicara cepat berturut-turut, ucapan bisa terbuang
   (`speechEvents penuh`) krn orchestration-loop masih memproses giliran
   sebelumnya. Belum ada UX utk memberi sinyal "sedang diproses" ke user.
2. **LLM hook SUDAH diimplementasikan & diuji nyata (QWEN_PROXY DAN
   CLAUDE_PROXY)** — lihat "Yang SUDAH diverifikasi" di atas. Yang BELUM
   diuji: (a) sesi percakapan panjang (>beberapa giliran) dgn LLM aktif;
   (b) uji di lingkungan RAM lega (mis. VPS) utk pisahkan efek bug
   `HALS_OverloadMessage` (lihat di atas) dari latensi LLM murni. **SUDAH
   diperbaiki bug nyata**: `resolveTalkLLM` (`cmd_talk.go`) SEMPAT
   auto-persist endpoint ke `settings.json` tiap kali beda dari yg
   tersimpan — efeknya sekali user coba `--llm-endpoint` proxy lain utk
   uji coba, endpoint itu "nyangkut" permanen TAPI API key tetap fallback
   ke urutan lain (`QWEN_PROXY_API_KEY` duluan) — kombinasi endpoint-A +
   apiKey-B mismatch, HTTP 401 TANPA sinyal penyebabnya. Fix: endpoint LLM
   TIDAK PERNAH ditulis balik ke settings.json lagi, selalu diresolusi
   ulang dari flag>env>`.env` tiap run (konsisten dgn field settings lain).
3. **Model DTLN tanpa hosting publik permanen** — hasil konversi manual
   (TFLite→ONNX via `tf2onnx`), settings.json punya `dtlnUrlBase` KOSONG by
   design (lihat `resolve/dtln.go`) — user wajib `set-url --dtln <url>`
   manual atau pakai `--dtln-dir` tiap kali sampai model itu di-host di
   suatu tempat permanen.
4. **Audio >30 detik per giliran** — `stt/chunk.go` sengaja TIDAK
   implementasi sliding-window, cuma window native Whisper 30s. Cukup utk
   giliran percakapan pendek (target utama), bukan transkripsi panjang.
5. **Bagian VAD hangover 160ms, barge-in RMS v2, ListenTimeout,
   backchannel exemption BELUM diuji nyata setelah diimplementasikan** —
   lihat pola arsitektur #11-14. Barge-in v2 SUDAH diuji nyata sekali
   (giliran multi-kalimat panjang berhasil diinterupsi, log `barge-in
   terdeteksi` muncul tepat waktu) SEBELUM refactor RMS guard v1->v2 &
   sebelum ListenTimeout/backchannel ditambahkan — verifikasi ITU
   dilakukan thd kode versi sebelumnya (holdoff Silero VAD v1, bukan RMS
   v2 skrg). `SpeechHangover=160ms` (turun dari 600ms awal) BELUM diuji
   nyata sama sekali — cuma diverifikasi lewat pengukuran offline thd
   file WAV, BUKAN percakapan mic+speaker sungguhan. JANGAN klaim "barge-in
   v2 bekerja" atau "kalimat berkoma tidak terpotong" tanpa uji nyata
   ulang thd kode SEKARANG.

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
├── llmhook/                # interface Hook + NewOpenAIHook (proxy OpenAI-compatible)
├── talkmode/                # orkestrasi giliran, dipecah per tanggung jawab:
│   ├── session.go          #   Session lifecycle (NewSession/Start/Stop/state)
│   ├── hop.go               #   onHop/hopWorker/processHop/evaluateSpeechGate/handleBargeIn (real-time mic-loop)
│   ├── orchestration.go     #   orchestrationLoop/processTurn/waitPlaybackDone/buildTurnHistory
│   ├── turn.go               #   RunTurn (STT->LLM->TTS) + isBackchannel
│   └── speaker.go, state.go  #   Speaker antrian playback, TurnState enum
└── cmd/{aec-smoke,stt-poc,vad-smoke}/  # tool debug/verifikasi manual, BUKAN produksi
```

## Pola arsitektur penting yang WAJIB dipahami sebelum ubah kode

1. **Precedence config**: flag > env > settings.json > default embedded —
   sama persis pola `tts-go`. Trust-on-first-download: ganti URL via
   `set-url` mengosongkan hash, verifikasi ulang di download berikutnya.

2. **Dua granularity audio berbeda yang HARUS disatukan manual**: AEC
   beroperasi per `aec.BlockShift` (128 sample/8ms), VAD per `vad.ChunkSize`
   (512 sample/32ms) — rasio 4:1 pas, tapi `vad.Detector.Process` MEWAJIBKAN
   ukuran chunk persis. `talkmode/hop.go`'s `vadPending` buffer (field-nya
   ada di `Session` struct, `session.go`) menangani ini — JANGAN panggil
   `VAD.Process` langsung dari hop AEC tanpa buffer ini (bug nyata yang
   pernah terjadi & diperbaiki, lihat commit M4).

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

8. **`onHop` HANYA copy ke channel, TIDAK PERNAH panggil AEC/VAD/BargeIn
   langsung** (`talkmode/hop.go`) — `onHop` dipanggil di thread
   real-time CoreAudio (kontrak semua API audio: dilarang alokasi/blocking/
   cgo panjang di situ). Kerja berat ada di `processHop`, dijalankan
   `hopWorker` goroutine terpisah (dikunci `runtime.LockOSThread()`) yg
   menerima hop dari channel `hopEvents`. Ini BUKAN sekadar gaya kode —
   melanggarnya menyebabkan heap corruption intermiten nyata (lihat bug #1
   di bagian Status). Kalau butuh ubah `processHop`, JANGAN pindahkan
   kerjanya balik ke `onHop` demi "simpel".

9. **Semua `ort.NewDynamicAdvancedSession` WAJIB `SessionOptions` eksplisit**
   (`SetIntraOpNumThreads` + `AddSessionConfigEntry allow_spinning=0`) — jangan
   pernah `nil` lagi. Default ONNX Runtime = thread pool seukuran SELURUH
   core CPU per session, DAN tiap session dapat thread pool TERPISAH
   (bukan dibagi) meski `SessionOptions` yg sama di-pass ke beberapa
   session. Dgn 11 session ONNX aktif bersamaan di talk-mode, ini
   menyebabkan CPU >200% idle (spin-wait) DAN thread oversubscription yg
   merusak kualitas audio (lihat bug #5). Nilai yg sudah di-tuning by
   uji nyata (JANGAN naikkan tanpa uji ulang end-to-end mic+speaker, bukan
   cuma microbenchmark headless): AEC=1, VAD=1, STT=2, TTS=2.

10. **`wav.ResampleHQ` (BUKAN `ResampleLinear`) untuk audio yg akan
    DIDENGAR manusia** — `ResampleLinear` (interpolasi linear murni, tanpa
    anti-aliasing filter) menghasilkan distorsi "muffled/underwater" yg
    terdengar jelas saat DOWNSAMPLE (lihat bug #4). `ResampleHQ` (low-pass
    FIR windowed-sinc sebelum decimation) dipakai di `talkmode/turn.go`
    utk PCM TTS sebelum `Speaker.Feed`. `ResampleLinear` TETAP dipakai apa
    adanya di jalur STT/AEC (feature extraction, exact-match numerik
    Python, BUKAN playback — telinga manusia tidak mendengarnya langsung).

11. **`SpeechHangover=160ms`** (`talkmode/session.go`) — jeda hening
    MINIMUM sebelum ucapan user dianggap selesai (`evaluateSpeechGate` di
    `hop.go`). Nilai ini DIUKUR LANGSUNG dari data project sendiri (jeda
    koma sesungguhnya via pipeline Silero VAD produksi = 160ms pd kalimat
    uji "Kalau kamu bisa mendengarku, tolong balas ya." — BUKAN port kasar
    dari nilai lain). Riwayat: versi PERTAMA fix bug pemotongan kalimat
    prematur sempat pakai 600ms (port dari `FarHoldoff` v1 barge-in,
    konteksnya beda) — diturunkan ke 160ms SETELAH pengukuran ulang thd
    data nyata menunjukkan itu jauh lebih konservatif dari yg diperlukan.
    JANGAN naikkan lagi tanpa data baru dari uji nyata.

12. **`ListenTimeout=4s`** (`talkmode/session.go`, dicek di `processHop`
    SEBELUM `AEC.Process` — lihat `hop.go`) — batas Listening pasca-
    barge-in (lihat `handleBargeIn`) TANPA ucapan susulan sebelum kembali
    Idle scr paksa. Mitigasi kasus tepi: barge-in trigger dari RMS energy
    guard (lihat poin #13) yg NILAI belum final bisa false-positive, tanpa
    timeout ini sesi menggantung selamanya di `Listening`. Nilai 4 detik
    BELUM diverifikasi empiris (beda dari `SpeechHangover` di atas) — cuma
    estimasi akal sehat, WAJIB dituning ulang stlh uji nyata.

13. **Far-end guard barge-in v2: RMS energi real-time, BUKAN Silero VAD +
    holdoff waktu (v1)** (`vad/bargein.go`) — v1 (holdoff 600ms berbasis
    Silero VAD far-end) TERBUKTI GAGAL utk ucapan panjang: prob Silero pd
    sinyal far-end TTS MURNI tetap >=0.3 di 73.9% chunk sepanjang kalimat
    4.3 detik (diverifikasi langsung, bukan asumsi) — holdoff terus
    diperpanjang SELAMA AI bersuara, gate praktis TIDAK PERNAH terbuka.
    v2 membandingkan RMS mic vs RMS far-end SAAT INI (`FarEnergyRatio=3.0`)
    + noise-floor mic ter-adaptasi EMA (`MicNoiseMargin=6.0`) — independen
    dari durasi ucapan AI. **Kedua nilai constant itu estimasi AWAL** dari
    data lama (`aec-smoke-clean.wav`/`aec-smoke-raw.wav`, skenario user
    DIAM total) — BELUM diverifikasi empiris thd skenario user BENAR-BENAR
    menyela (RMS ucapan manusia sungguhan blm terukur), WAJIB dituning
    ulang kalau uji nyata menunjukkan false-trigger/tidak-trigger.
    `BargeInDetector` v2 juga cuma pakai SATU sesi Silero (mic), far-end
    TIDAK LAGI Silero (mengurangi 1 dari 11 sesi ONNX aktif).

14. **`isBackchannel` melewati LLM+TTS utk kata pengisi** (`talkmode/turn.go`)
    — transkrip yg SAMA PERSIS dgn satu kata di `backchannelWords` (mis.
    "hmm"/"oh"/"iya", daftar BELUM final/blm diverifikasi empiris) atau
    kosong, `RunTurn` return `ErrBackchannel`, `processTurn` (`orchestration.go`)
    skip TTS+histori+Speaking, langsung kembali Idle. CATATAN ARSITEKTUR:
    kalau giliran berasal dari barge-in, audio AI SUDAH TERLANJUR di-flush
    SEBELUM STT tahu isinya cuma backchannel (trade-off sadar demi latensi
    — barge-in trigger dari RMS+Silero real-time, BUKAN nunggu STT) — yg
    dicegah heuristik ini CUMA round-trip LLM+TTS percuma, BUKAN mencegah
    audio AI sempat terpotong sesaat.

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

1. **Bandingkan latensi CLAUDE_PROXY vs QWEN_PROXY end-to-end via talk-mode**
   — QWEN_PROXY terukur 7-8.5 detik/panggilan (giliran total 13-19 detik,
   lihat "Yang BELUM diverifikasi #2" di atas), diduga sebagian krn model
   reasoning-nya. Uji: `go-voice talk --llm-endpoint "$CLAUDE_PROXY_URL"
   --llm-api-key "$CLAUDE_PROXY_API_KEY" --llm-model claude-haiku-4-5-20251001`
   (model non-reasoning tercepat yg tersedia di proxy itu, dikonfirmasi
   hidup via `curl /v1/models` — 2.1 detik utk satu panggilan singkat
   standalone, TAPI belum diukur end-to-end talk-mode dgn STT+TTS
   bersamaan). Kalau lebih cepat & kualitas balasan setara/lebih baik,
   pertimbangkan ganti default `resolveTalkLLM` (`cmd_talk.go`) dari
   QWEN_PROXY ke CLAUDE_PROXY — TUNGGU keputusan user eksplisit, jangan
   ganti default diam-diam.
2. **Uji talk-mode di VPS RAM besar (36GB)** — mesin dev saat ini
   (MacBook Air M1 8GB, fanless) sesekali kena bug level-sistem
   `HALS_OverloadMessage` (lihat catatan di atas) walau RAM "terlihat"
   lega di Activity Monitor (compressor menyerap sisa `unused`, `vm_stat`
   nunjukkan `Pages free` kecil). VPS RAM lega akan memisahkan efek bug
   level-OS ini dari latensi LLM murni — TAPI VPS biasanya tanpa
   mic+speaker fisik/CoreAudio (`audioio/` pakai malgo, backend beda per
   OS) — perlu dicek dulu apakah VPS target Linux (ALSA/PulseAudio) atau
   akan diakses lewat UI (lihat poin #3).
3. **Kalau mau tambah UI utk uji coba di VPS**: didiskusikan setelah poin
   #1-2 selesai — belum ada keputusan desain (web UI vs TUI remote vs
   lainnya), jangan asumsikan bentuknya sebelum user jelaskan kebutuhan.
4. Kalau mau kurangi delay STT lebih jauh (~9.8 detik/giliran pendek
   terasa lama utk percakapan natural, TERPISAH dari latensi LLM di poin
   #1): akar sebenarnya decoder Whisper TANPA KV-cache (`stt/decode.go`,
   `O(n²)`) — re-export model dgn KV-cache adalah fix akar (bukan cuma
   naikkan `SetIntraOpNumThreads` lebih jauh, sudah terbukti merusak
   kualitas audio, lihat bug #5).
5. Setelah LLM hook diuji cukup (proxy tercepat dipilih, VPS diverifikasi):
   pertimbangkan merge `feature/m0-skeleton` ke `main` (branch wajib untuk
   fitur baru, tunggu konfirmasi eksplisit user sebelum merge — sesuai
   aturan global).
