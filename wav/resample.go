package wav

// ResampleLinear (float32) & ResampleS16Linear (int16) mengubah sample rate
// via interpolasi linear — dipakai lintas sample rate berbeda antar komponen:
// tts-go/spike/aec-poc: TTS 44100Hz -> AEC 16000Hz, mic device rate -> 16000Hz
// utk STT, dst. Bukan resampler berkualitas produksi (tanpa anti-aliasing
// filter) — cukup utk kebutuhan project ini (echo/ucapan, bukan musik hi-fi).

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
