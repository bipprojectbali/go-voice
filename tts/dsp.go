package tts

import "math"

// Post-processing audio ringan (stdlib): pitch shift & gain. Tanpa library DSP.

// semitoneRatio mengubah jumlah semitone jadi rasio frekuensi (2^(n/12)).
func semitoneRatio(semitones float64) float64 {
	return math.Pow(2, semitones/12)
}

// resampleLinear mengubah sample-rate efektif dengan interpolasi linear.
// ratio > 1 → output lebih pendek (dimainkan lebih cepat → nada naik).
// Dipakai bersama kompensasi tempo di model agar hasil akhir = pitch-only.
func resampleLinear(in []float32, ratio float64) []float32 {
	if ratio <= 0 || len(in) < 2 {
		return in
	}
	outLen := int(float64(len(in)) / ratio)
	if outLen < 1 {
		outLen = 1
	}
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

// applyGain mengalikan amplitudo (gain linear, 1.0 = tak berubah). Hasil di-clamp
// ke [-1,1] di encoder WAV, jadi gain besar aman dari overflow (tetap clipping).
func applyGain(samples []float32, gain float64) {
	if gain == 1.0 {
		return
	}
	g := float32(gain)
	for i := range samples {
		samples[i] *= g
	}
}

// gainFromDB mengubah desibel jadi faktor linear (0 dB = 1.0).
func gainFromDB(db float64) float64 {
	return math.Pow(10, db/20)
}
