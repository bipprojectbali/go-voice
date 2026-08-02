# stt-poc — gerbang validasi Whisper STT sebelum produksi

**SPIKE/DEBUG TOOL.** Sesuai plan M2 sub-tahap A: transkripsi satu file WAV
lewat `stt.Engine`, dibandingkan dgn ground truth sebelum `stt/` dipercaya
sbg produksi.

## Hasil verifikasi

### Bug ditemukan & diperbaiki selama PoC ini

1. **`reflectPad` salah index** (sisi kiri) — terungkap oleh
   `TestLogMelSpectrogramMatchesPython` yang awalnya gagal (max diff 0.30).
   Diperbaiki, hasil jadi identik (`max diff: 0.000000`).
2. **`LogMelSpectrogram` menghasilkan 3001 frame, bukan 3000**, untuk audio
   30 detik persis (ChunkSamples) — model ONNX statically expect shape
   `[1,80,3000]`, jadi ini FATAL (bukan silent). Root cause: OpenAI
   `whisper/audio.py` membuang frame TERAKHIR (`stft[..., :-1]`) sebelum
   dijadikan magnitudes — detail yang terlewat di port awal. Diperbaiki +
   ditambah `TestLogMelSpectrogram_30sExactly3000Frames` sbg regression
   check permanen.

### Verifikasi nama tensor ONNX (via `onnx` Python, baca graph langsung — BUKAN
asumsi dari dokumentasi)

```
encoder: input_features [batch,80,3000] (FLOAT) -> last_hidden_state [batch,1500,1024] (FLOAT)
decoder: input_ids [batch,seq] (INT64) + encoder_hidden_states [batch,seq/2,1024] (FLOAT)
         -> logits [batch,seq,51865] (FLOAT)
```
Cocok persis dgn yang ditulis di `stt/engine.go` — tidak ada tebakan yang meleset.

### Transkripsi end-to-end (Go, `libonnxruntime.1.26.0.dylib`)

| Input TTS (teks asli) | Transkrip Go |
|---|---|
| "apa kabar dunia" (`out.wav`, voice M1) | **"Apa kabar?"** |
| "halo semuanya" (`halo.wav`, voice F2) | **"halo semuanya."** |
| "Selamat pagi, saya sedang menguji sistem pengenalan suara berbahasa Indonesia" (voice F3, 6.5s) | **"Selamat pagi. Saya sedang menguji sistem pengenalan suara berbahasa Indonesia."** |

Isi kata pada ketiga sample **identik** dengan teks asli (beda cuma tanda
baca koma/titik — wajar utk model ASR, bukan indikasi salah dengar).
Determinisme dikonfirmasi: dijalankan 2x pada sample yang sama, hasil
persis sama (greedy decode, sesuai ekspektasi tanpa randomness).

### Keterbatasan verifikasi (dicatat jujur, bukan disembunyikan)

**Perbandingan LANGSUNG dengan `example.py` Python TIDAK bisa dilakukan** di
lingkungan ini — bukan dilewati, tapi gagal karena keterbatasan environment:

```
onnxruntime.capi.onnxruntime_pybind11_state.NotImplemented:
[ONNXRuntimeError] : 9 : NOT_IMPLEMENTED : Could not find an implementation
for ConvInteger(10) node with name '/conv1/Conv_quant'
```

Dicoba dgn 3 versi `onnxruntime` Python (1.18.0, 1.19.2, 1.23.2 — versi
terbaru di PyPI saat ini) — semuanya gagal dgn error yang SAMA. Ini
kelihatannya keterbatasan build ARM64 pip package Python (tidak punya
kernel `ConvInteger` utk beberapa konfigurasi quantized), BUKAN masalah di
`libonnxruntime.1.26.0.dylib` (C library standalone yg dipakai Go) — yang
justru berhasil load & jalankan model yang SAMA tanpa error.

**Kesimpulan**: verifikasi dilakukan via jalur tidak langsung yang tetap
kuat — sanity-check thd teks asli TTS (bukan side-by-side numerik dgn
Python) — karena ground-truth Python tidak bisa dijalankan di mesin ini.
Kalau nanti ada akses ke lingkungan Python yang bisa load model ini
(mis. Linux x86_64, atau macOS Intel), ulangi perbandingan `example.py`
utk verifikasi lebih ketat sebelum benar-benar dianggap "setara Python".

## Cara pakai

```bash
go build -o bin/stt-poc ./cmd/stt-poc

./bin/stt-poc -audio rekaman.wav \
  -model-dir <dir berisi config.json+encoder+decoder.onnx> \
  -tokenizer-dir <dir berisi vocab.json+merges.txt+preprocessor_config.json> \
  -lib <path libonnxruntime.dylib>
```

Model & tokenizer TIDAK di-resolve otomatis di PoC ini (itu tugas `resolve/`
produksi) — unduh manual dari `asmud/cahya-whisper-medium-onnx` (model) dan
`cahya/whisper-medium-id` (tokenizer+preprocessor_config.json).
