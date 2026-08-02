# vad — Silero VAD + Barge-in detector

Model `silero_vad.onnx` (2.2MB, MIT license, `snakers4/silero-vad`) **TIDAK
di-commit** ke repo (`.gitignore`) — unduh manual utk development/test lokal:

```bash
curl -sL "https://raw.githubusercontent.com/snakers4/silero-vad/master/src/silero_vad/data/silero_vad.onnx" \
  -o vad/testdata/silero_vad.onnx
```

Produksi (`go-voice` binary) meresolusi model ini otomatis via
`resolve.EnsureVAD` (cache→download→verify, sama pola dgn model lain) — file
manual di `testdata/` HANYA dipakai `go test` verifikasi numerik.

## Verifikasi tensor model (dilakukan, bukan diasumsikan)

Nama & shape tensor dikonfirmasi LANGSUNG dari graph model (`onnx.load`
Python) + forward-pass nyata, BUKAN ditebak dari dokumentasi:

```
input:  input [1,512] FLOAT, state [2,1,128] FLOAT, sr [1] INT64
output: output [1,1] FLOAT (probabilitas), stateN [2,1,128] FLOAT
```

Catatan: `sr` sbg tensor shape `[1]` (bukan scalar murni `()`) — package
`onnxruntime_go` (Go) menolak shape kosong (`Shape.Validate()` ->
`ZeroShapeLengthError`), dan diverifikasi model menerima `[1]` dgn hasil
identik dgn scalar Python.

Chunk size **wajib 512 sample** utk 16kHz (diuji langsung: 256 diterima tapi
utk konfigurasi 8kHz; 1024/1536 GAGAL dgn error shape LSTM internal model).

## Test

`go test ./vad/...` default (tanpa env var) — cuma test yg tidak butuh
runtime ONNX (`TestDetector_loadMissingFile`, semua test `bargein_test.go`
yg pakai state gate murni via fake prob+fake time).

Test yg butuh model+runtime asli (env-gated, TIDAK jalan default):

```bash
curl -sL ".../silero_vad.onnx" -o vad/testdata/silero_vad.onnx  # sekali saja
GOVOICE_ONNXRUNTIME_LIB=<path libonnxruntime.dylib> \
GOVOICE_SILERO_VAD_ONNX=testdata/silero_vad.onnx \
  go test ./vad/... -v
```

`TestDetectorMatchesPython` membandingkan `Detector.Process` (state RNN
dibawa antar-chunk berurutan) dgn fixture `onnxruntime` Python — WAJIB
diverifikasi krn state RNN yg salah dibawa/ke-reset tanpa sengaja membuat
deteksi salah TANPA error yg jelas (model tetap "jalan", cuma prob keliru).

## Barge-in: nilai konstanta EMPIRIS, jangan tuning ulang

`SileroThreshold=0.9`, `SileroConsecutive=3`, `FarThreshold=0.3`,
`FarHoldoff=600ms` — hasil pengukuran nyata (speaker+mic laptop) di
`bargein.py` (project `wibu-agent`, dibaca sbg referensi, TIDAK disalin).

Poin PALING PENTING (koreksi yg sempat terjadi di riset asli, jangan
diulangi): **far-end guard WAJIB aktif**, BUKAN opsional. Pengukuran
pertama (median prob echo=0.010, akumulasi buffer) menyesatkan — diukur
ULANG secara streaming (kondisi nyata): median echo=0.143 TAPI p90=1.000,
43.9% chunk echo LOLOS pd ambang 0.90 tanpa far-end guard. Menaikkan
threshold TIDAK menolong (Silero menilai "suara manusia" secara umum, dan
residu echo TTS MEMANG terdengar seperti suara manusia baginya).
