package wav

import "math"

// ResampleLinear (float32) & ResampleS16Linear (int16) mengubah sample rate
// via interpolasi linear — dipakai lintas sample rate berbeda antar komponen:
// tts-go/spike/aec-poc: TTS 44100Hz -> AEC 16000Hz, mic device rate -> 16000Hz
// utk STT, dst. Bukan resampler berkualitas produksi (tanpa anti-aliasing
// filter) — cukup utk kebutuhan project ini (echo/ucapan, bukan musik hi-fi)
// KECUALI utk audio yg BENAR-BENAR diputar/didengar manusia (lihat
// ResampleHQ) — interpolasi linear murni saat DOWNSAMPLE terbukti
// menghasilkan distorsi "muffled/underwater" yg terdengar jelas oleh
// telinga manusia (bug nyata: playback TTS talk-mode terdengar seperti
// "speaker terendam air"/"speaker rusak", ditemukan lewat uji coba mic+
// speaker sungguhan, BUKAN cuma dugaan) — kernel interpolasi linear
// berperilaku sbg low-pass filter kasar (roll-off lambat, tanpa attenuasi
// stopband yg cukup), berbeda dari sekadar "kurang presisi" biasa.

// ResampleLinear resample sample float32 dari srcRate ke dstRate.
func ResampleLinear(in []float32, srcRate, dstRate int) []float32 {
	if srcRate == dstRate || len(in) < 2 {
		return in
	}
	ratio := float64(srcRate) / float64(dstRate)
	outLen := int(float64(len(in)) / ratio)
	out := make([]float32, outLen)
	for i := 0; i < outLen; i++ {
		src := float64(i) * ratio
		idx := int(src)
		frac := src - float64(idx)
		if idx+1 < len(in) {
			out[i] = in[idx]*float32(1-frac) + in[idx+1]*float32(frac)
		} else {
			out[i] = in[len(in)-1]
		}
	}
	return out
}

// ResampleS16Linear resample sample int16 dari srcRate ke dstRate.
func ResampleS16Linear(in []int16, srcRate, dstRate int) []int16 {
	if srcRate == dstRate || len(in) < 2 {
		return in
	}
	ratio := float64(srcRate) / float64(dstRate)
	outLen := int(float64(len(in)) / ratio)
	out := make([]int16, outLen)
	for i := 0; i < outLen; i++ {
		src := float64(i) * ratio
		idx := int(src)
		frac := src - float64(idx)
		if idx+1 < len(in) {
			out[i] = int16(float64(in[idx])*(1-frac) + float64(in[idx+1])*frac)
		} else {
			out[i] = in[len(in)-1]
		}
	}
	return out
}

// S16ToF32 mengubah sample int16 ke float32 [-1,1].
func S16ToF32(s []int16) []float32 {
	out := make([]float32, len(s))
	for i, v := range s {
		out[i] = float32(v) / 32768.0
	}
	return out
}

// F32ToS16 mengubah sample float32 [-1,1] ke int16 (clamp).
func F32ToS16(s []float32) []int16 {
	out := make([]int16, len(s))
	for i, v := range s {
		if v > 1 {
			v = 1
		} else if v < -1 {
			v = -1
		}
		out[i] = int16(v * 32767)
	}
	return out
}

// ResampleHQ resample sample float32 dari srcRate ke dstRate dgn kualitas
// jauh lebih baik dari ResampleLinear utk DOWNSAMPLE (srcRate > dstRate) —
// low-pass FIR windowed-sinc (Hamming window, cutoff di Nyquist dstRate)
// diterapkan SEBELUM decimation, supaya frekuensi di atas Nyquist target
// dibuang dulu (bukan "terlipat balik" jadi aliasing) dan tidak ada
// smoothing kasar dari interpolasi linear murni (root cause "muffled/
// underwater" — lihat komentar package). Utk UPSAMPLE (srcRate < dstRate)
// filter tetap diterapkan (tidak berbahaya, cuma sedikit lebih halus) tapi
// manfaatnya kecil krn tidak ada informasi yg dibuang. Pakai fungsi ini
// (BUKAN ResampleLinear) utk audio yg akan DIDENGAR manusia (mis. PCM TTS
// sebelum diputar speaker) — ResampleLinear tetap dipakai apa adanya di
// jalur STT/AEC (feature extraction, bukan playback, sudah tervalidasi
// exact-match numerik thd Python, JANGAN diganti tanpa verifikasi ulang).
//
// Trade-off: O(len(in) * tapLen) — jauh lebih mahal dari ResampleLinear,
// tapi utk satu balasan TTS (durasi detik, bukan real-time per-hop) itu
// dapat diabaikan dibanding manfaat kualitas audionya.
func ResampleHQ(in []float32, srcRate, dstRate int) []float32 {
	if srcRate == dstRate || len(in) < 2 {
		return in
	}

	// Cutoff filter = min(srcRate, dstRate)/2 (Nyquist rate terendah dari
	// keduanya) — utk downsample itu Nyquist dstRate (buang frekuensi yg
	// tidak akan bisa direpresentasikan di rate baru); utk upsample itu
	// Nyquist srcRate (tidak ada frekuensi baru utk dibuat, sekadar smoothing).
	nyquist := float64(dstRate)
	if srcRate < dstRate {
		nyquist = float64(srcRate)
	}
	cutoff := nyquist / 2.0 / float64(srcRate) // dinormalisasi thd srcRate (0..0.5)

	filtered := lowPassFIR(in, cutoff)

	ratio := float64(srcRate) / float64(dstRate)
	outLen := int(float64(len(filtered)) / ratio)
	out := make([]float32, outLen)
	for i := 0; i < outLen; i++ {
		src := float64(i) * ratio
		idx := int(src)
		frac := src - float64(idx)
		if idx+1 < len(filtered) {
			out[i] = filtered[idx]*float32(1-frac) + filtered[idx+1]*float32(frac)
		} else if idx < len(filtered) {
			out[i] = filtered[idx]
		}
	}
	return out
}

// lowPassFIR: low-pass filter windowed-sinc (Hamming window), tapLen ganjil
// dipilih cukup panjang (63 tap) utk roll-off tajam tanpa membebani CPU
// berlebihan pada durasi audio percakapan pendek (bukan real-time per-hop —
// dipanggil sekali per balasan TTS, lihat pemanggil di talkmode/turn.go).
// cutoff dinormalisasi thd sample rate INPUT (0..0.5, 0.5 = Nyquist).
func lowPassFIR(in []float32, cutoff float64) []float32 {
	const tapLen = 63 // ganjil -> filter simetris, fase linear
	const half = tapLen / 2

	kernel := make([]float64, tapLen)
	var sum float64
	for i := 0; i < tapLen; i++ {
		n := float64(i - half)
		var sinc float64
		if n == 0 {
			sinc = 2 * cutoff
		} else {
			sinc = math.Sin(2*math.Pi*cutoff*n) / (math.Pi * n)
		}
		// Hamming window — trade-off standar antara lebar transisi &
		// attenuasi stopband, cukup utk kebutuhan speech (bukan mastering).
		window := 0.54 - 0.46*math.Cos(2*math.Pi*float64(i)/float64(tapLen-1))
		kernel[i] = sinc * window
		sum += kernel[i]
	}
	// Normalisasi supaya gain DC (frekuensi 0) tepat 1.0 — tanpa ini
	// volume keseluruhan bisa naik/turun dari yg diharapkan.
	for i := range kernel {
		kernel[i] /= sum
	}

	out := make([]float32, len(in))
	for i := range in {
		var acc float64
		for k := 0; k < tapLen; k++ {
			srcIdx := i + k - half
			if srcIdx < 0 {
				srcIdx = 0
			} else if srcIdx >= len(in) {
				srcIdx = len(in) - 1
			}
			acc += float64(in[srcIdx]) * kernel[k]
		}
		out[i] = float32(acc)
	}
	return out
}
