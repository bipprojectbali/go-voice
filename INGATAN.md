# INGATAN.md

Ringkasan konteks untuk agent Claude Code yang melanjutkan sesi ini di
lingkungan baru (**VPS Debian, RAM lebih besar**). Baca ini SEBELUM baca
`CLAUDE.md` — ini menjelaskan *cerita* di baliknya, `CLAUDE.md` adalah
*rujukan teknis* yang lebih detail & sudah diupdate mengikuti sesi ini.

## Konteks migrasi: kenapa pindah ke VPS

Mesin dev sebelumnya (MacBook Air M1, 8GB RAM, fanless) punya masalah
non-kode yang berulang mengganggu uji coba audio real-time: bug level-OS
macOS (`HALS_OverloadMessage: exceeding io cycle budget`) dipicu RAM sistem
ketat — lihat `CLAUDE.md`'s "Bug LEVEL-SISTEM" untuk detail. User pindah ke
VPS Debian RAM besar (36GB disebut di percakapan sebelumnya) untuk
memisahkan efek bug level-sistem itu dari masalah kode sungguhan.

**BELUM ADA VERIFIKASI APA PUN bahwa go-voice bisa jalan di Linux/Debian.**
Semua development & testing sejauh ini murni di macOS (darwin/arm64). Ini
BUKAN portingan yang sudah selesai — ini titik awal migrasi.

## Yang WAJIB dicek/dikerjakan pertama kali di VPS Debian (belum pernah dicoba)

1. **`audioio/` pakai `github.com/gen2brain/malgo`** (binding Go ke
   miniaudio) — mendukung Linux via PulseAudio/ALSA/JACK (dikonfirmasi via
   dokumentasi resmi malgo), cgo link `-ldl` di Linux (bukan link langsung
   ke libasound/libpulse — kemungkinan dynamic-load saat runtime). **BELUM
   diverifikasi**: apakah VPS (biasanya headless, TANPA server audio aktif
   spt PulseAudio yg butuh session desktop) punya device audio SAMA SEKALI.
   VPS pada umumnya TIDAK punya mic/speaker fisik — ini kemungkinan BESAR
   jadi blocker utama migrasi, bukan sekadar masalah instalasi paket.
   **Pertanyaan yang harus dijawab pengguna/agent lanjutan sebelum lanjut**:
   apakah VPS ini akan diakses via audio virtual (PulseAudio network/RTP,
   ALSA loopback, atau device audio USB passthrough), atau rencananya
   talk-mode di VPS akan diakses lewat UI/klien terpisah yang pegang
   mic+speaker fisik (browser WebRTC dsb) sementara VPS cuma jalankan
   STT/LLM/AEC/VAD/TTS? Ini KEPUTUSAN ARSITEKTUR yang belum diambil — lihat
   bagian "Rencana UI" di bawah, itu SEBABNYA user minta bahas UI setelah
   verifikasi lokal (belum sempat dibahas krn sesi terpotong ke migrasi ini).
2. **ONNX Runtime**: kode selama ini pakai `libonnxruntime.1.26.0.dylib`
   (macOS) via `resolve/lib.go`'s `LibDefaultURL`
   (`https://envman.wibudev.com/api/public/storage/tts/libonnxruntime.1.26.0.dylib`)
   — **file itu binary macOS, TIDAK akan jalan di Linux**. Perlu:
   - Unduh/build `libonnxruntime.so` versi **1.26.0** (WAJIB versi sama
     persis — `github.com/yalue/onnxruntime_go v1.31.0` yg dipakai project
     ini kemungkinan sensitif versi ABI) untuk Linux x64, sumber resmi:
     `github.com/microsoft/onnxruntime/releases/tag/v1.26.0` (asset
     `onnxruntime-linux-x64-1.26.0.tgz`, berisi `.so` di folder `lib/`).
   - Pakai flag `--lib <path-ke-.so>` atau env `ONNXRUNTIME_LIB` (lihat
     `resolveTalkLib` di `cmd_talk.go`) — JANGAN andalkan `LibDefaultURL`
     bawaan (itu URL file `.dylib`, akan gagal dipakai `dlopen` di Linux).
   - `resolve/lib.go`'s `LibFileName`/`LibSHA256`/`LibDefaultURL` HARDCODE
     nama file `.dylib` — kemungkinan perlu ditambah variant Linux (belum
     ada percabangan `GOOS` di kode manapun, dikonfirmasi lewat grep: tidak
     ada `//go:build` tag apa pun di seluruh repo). Ini gap arsitektur
     nyata yang perlu diputuskan: tambah deteksi `runtime.GOOS` di resolver,
     atau cukup selalu wajibkan `--lib` eksplisit di Linux (lebih sederhana,
     konsisten dgn DTLN yg juga wajib eksplisit).
3. **Semua model lain (Whisper, VAD Silero, TTS Supertonic, DTLN-aec)**
   adalah file `.onnx` murni — TIDAK platform-specific, seharusnya jalan
   sama persis di Linux tanpa perubahan (ONNX Runtime abstraksi platform
   di level lib, bukan di level model).
4. **Build**: `go build -o go-voice .` seharusnya bekerja sama (butuh cgo
   aktif krn `onnxruntime_go` & `malgo` keduanya cgo — pastikan `gcc`/build
   tools terpasang di image Debian, `CGO_ENABLED=1` default di Go kalau
   toolchain C ada).

## Ringkasan pekerjaan sesi terakhir (branch `feature/m0-skeleton`, BELUM di-merge/push)

Sesi ini (sebelum migrasi VPS) mengerjakan dua fase besar setelah semua 5
milestone M0-M4 selesai:

### Fase A — LLM hook (SUDAH commit, hash `81cf030`)
Implementasi `llmhook.NewOpenAIHook` (OpenAI-compatible chat-completions),
loader `.env` sederhana (`dotenv.go`), wiring `resolveTalkLLM` di
`cmd_talk.go` (precedence flag>env>settings.json>`.env`, default
`QWEN_PROXY_URL`). **Diuji nyata via mic+speaker**: balasan LLM relevan
(bukan echo), thd QWEN_PROXY DAN CLAUDE_PROXY (proxy Anthropic yg
ternyata berasal dari sesi/langganan Claude Code user, BUKAN API key
Anthropic terpisah — relevan soal kuota kalau dipakai berat).

### Fase B — VAD hangover + barge-in redesign (BELUM commit, working tree)
User melaporkan akurasi STT rendah (50-70%) & AI tidak bisa disela saat
bicara panjang. Root cause DITEMUKAN via verifikasi konkret (bukan
tebakan):
- **Akurasi rendah BUKAN masalah model STT** — dibuktikan berdampingan
  dgn qwen3-asr (`~/.wibu/stt/stt-crispasr`) di audio sintetis: keduanya
  akurat. Akar sebenarnya: VAD memotong kalimat prematur di jeda koma
  (SATU chunk 32ms tanpa hangover) — kalimat "Kalau kamu bisa
  mendengarku, tolong balas ya." terbukti terpecah jadi 2 giliran
  terpisah lewat pengukuran langsung.
- **Barge-in nyaris tak pernah trigger utk ucapan AI panjang** — far-end
  guard v1 (Silero VAD + holdoff 600ms) terbukti gagal: prob Silero pd
  sinyal far-end TTS MURNI tetap tinggi 73.9% durasi ucapan, holdoff
  terus diperpanjang, gate nyaris tak pernah terbuka.

**Fix yang sudah diimplementasikan** (build/vet/fmt/136 test bersih,
TAPI belum diuji nyata mic+speaker sejak perubahan ini — lihat
`CLAUDE.md`'s "Yang BELUM diverifikasi" poin 5):
1. `SpeechHangover=160ms` (turun dari 600ms awal, nilai FINAL diukur
   langsung dari data project sendiri, bukan tebakan) — `talkmode/hop.go`'s
   `evaluateSpeechGate`.
2. Far-end guard v1→v2: dari Silero VAD+holdoff jadi **RMS energi
   real-time** (`vad/bargein.go`) — `FarEnergyRatio=3.0`,
   `MicNoiseMargin=6.0` (nilai AWAL, BELUM final, perlu tuning via uji
   nyata).
3. `ListenTimeout=4s` — drop-turn kalau barge-in trigger tanpa ucapan
   susulan (mitigasi false-positive RMS guard baru).
4. Auto re-generate setelah barge-in — histori ditandai
   `[balasan ini disela oleh pengguna sebelum selesai]` kalau terpotong.
5. Backchannel exemption (`isBackchannel` di `talkmode/turn.go`) — kata
   pengisi ("hmm"/"oh"/"iya" dst) skip LLM+TTS, hemat round-trip.
6. `talkmode/session.go` (502 baris, atas limit Rule 8) dipecah jadi
   `session.go`+`hop.go`+`orchestration.go` (masing2 <300 baris).

Ketiga ide (#1-3 di atas) berasal dari riset perbandingan 8 repo voice-agent
publik (dicatat di transcript percakapan, TIDAK di-copy kode-nya —
cuma pola/angka yang divalidasi ulang thd data project sendiri sebelum
dipakai). Detail lengkap tiap poin arsitektur ada di `CLAUDE.md`'s
"Pola arsitektur penting" #11-14.

## Bug lain yang ditemukan & diperbaiki sesi ini (non-arsitektur)

- **`resolveTalkLLM` auto-persist endpoint ke `settings.json`** — bug nyata
  (bukan cuma salah pakai): sekali user coba `--llm-endpoint` proxy lain
  utk uji coba, endpoint "nyangkut" permanen tapi API key tetap fallback
  ke urutan lain → mismatch endpoint+key → HTTP 401 tanpa sinyal jelas.
  Fix: endpoint LLM TIDAK PERNAH ditulis balik ke settings.json lagi.
- **Pesan `emptyOrDim`** (`commands.go`) sempat hardcode saran
  `set-url --dtln` utk SEMUA field kosong (termasuk `llmEndpoint` yg tak
  ada hubungannya) — sudah diperbaiki jadi hint per-field via parameter.
- **Log timing per-tahap** ditambah ke `RunTurn` (`talkmode/turn.go`) —
  timestamp+durasi STT/LLM/TTS/total tiap giliran, berguna diagnosis
  latensi (mis. QWEN_PROXY 7-8.5 detik/panggilan LLM, terpisah dari STT
  Whisper tanpa KV-cache yg juga lambat ~9.8 detik).

## File yang BELUM di-commit (working tree, branch `feature/m0-skeleton`)

```
 M CLAUDE.md
 M cmd_talk.go
 M talkmode/session.go       (dipecah, sekarang 227 baris)
 M talkmode/session_test.go  (dipecah, sekarang 46 baris)
 M talkmode/turn.go
 M vad/bargein.go
 M vad/bargein_test.go
?? talkmode/hop.go               (BARU — pemrosesan real-time per-hop)
?? talkmode/hop_test.go          (BARU)
?? talkmode/orchestration.go     (BARU — orkestrasi giliran)
?? talkmode/orchestration_test.go (BARU)
?? talkmode/turn_test.go         (BARU — test isBackchannel)
```

**Belum di-commit** karena menunggu uji nyata mic+speaker yang belum
sempat dilakukan sebelum keputusan migrasi VPS muncul di percakapan.
Sesuai kebiasaan wajib project ini (`CLAUDE.md`'s "Verifikasi sebelum
klaim selesai") — JANGAN commit dgn pesan "selesai" sebelum uji nyata,
tapi BOLEH commit dgn pesan yang jujur soal statusnya (mis.
"belum diuji nyata setelah redesain") kalau user minta checkpoint.

## Langkah logis berikutnya di VPS (urutan disarankan)

1. **Cek device audio VPS ADA/TIDAK** — kalau tidak ada mic/speaker fisik
   atau virtual, uji mic+speaker end-to-end TIDAK BISA dilakukan di VPS
   itu sendiri. Ini pertanyaan arsitektur yang harus diklarifikasi ke user
   dulu (lihat poin 1 di "Yang WAJIB dicek" di atas) — JANGAN asumsikan.
2. Setup `libonnxruntime.so` Linux (unduh manual dari rilis resmi
   Microsoft, path via `--lib`) — lihat poin 2 di atas.
3. `go build -o go-voice .`, `go test ./...` (test unit murni harus tetap
   jalan offline tanpa model, sama spt macOS — tidak platform-specific).
4. Kalau device audio tersedia (fisik/virtual): jalankan uji nyata yang
   TERTUNDA dari sesi sebelumnya (belum pernah dilakukan thd kode
   redesain VAD hangover/barge-in v2 terbaru) — dua skenario:
   - Kalimat berkoma tidak terpotong (hangover 160ms baru).
   - Barge-in tetap bekerja + `ListenTimeout` tidak mengganggu alur normal.
5. Setelah terverifikasi: commit Fase B (belum ada pesan commit final,
   working tree masih berubah) — TUNGGU konfirmasi eksplisit user
   sebelum push/merge (aturan global project, belum berubah).
6. **Rencana UI untuk uji coba di VPS** — user SUDAH menyebut minat ini
   di percakapan sebelumnya ("mungkin selanjutnya... membahas penambahan
   UI untuk ujicoba divps nantinya") tapi BELUM ada keputusan desain sama
   sekali (web UI browser WebRTC? TUI remote? passthrough audio lewat
   SSH/network?). JANGAN asumsikan bentuknya — tanya dulu, kebutuhannya
   sangat bergantung jawaban poin 1 di atas (device audio VPS).

## Hal yang TIDAK berubah dari `CLAUDE.md` (masih berlaku penuh)

Semua "Pola arsitektur penting" #1-10 di `CLAUDE.md` (precedence config,
granularity audio AEC/VAD, state machine playback-driven, dll) TETAP
berlaku — migrasi VPS tidak mengubah arsitektur inti, cuma lingkungan
eksekusi. Baca `CLAUDE.md` penuh setelah file ini utk detail teknis
lengkap (semua nomor pola arsitektur, riwayat bug, hasil verifikasi).
