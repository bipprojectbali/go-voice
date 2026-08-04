package talkmode

import "testing"

func TestIsBackchannel_singleFillerWordsAreBackchannel(t *testing.T) {
	cases := []string{"hmm", "Oh", "IYA", "  ya  ", "oke.", "ah!", "eh,"}
	for _, tc := range cases {
		if !isBackchannel(tc) {
			t.Errorf("isBackchannel(%q) = false, want true (kata pengisi tunggal)", tc)
		}
	}
}

func TestIsBackchannel_emptyTranscriptIsBackchannel(t *testing.T) {
	cases := []string{"", "   ", "..."}
	for _, tc := range cases {
		if !isBackchannel(tc) {
			t.Errorf("isBackchannel(%q) = false, want true (transkrip kosong)", tc)
		}
	}
}

func TestIsBackchannel_realSentencesAreNotBackchannel(t *testing.T) {
	cases := []string{
		"Halo, apakah kamu bisa mendengarku?",
		"Oh iya, tolong ingatkan saya beli beras",
		"iya benar",
		"Kalau kamu bisa mendengarku, tolong balas ya.",
		"ok saya paham sekarang tolong jelaskan lebih lanjut",
	}
	for _, tc := range cases {
		if isBackchannel(tc) {
			t.Errorf("isBackchannel(%q) = true, want false (kalimat sungguhan, BUKAN cuma kata pengisi)", tc)
		}
	}
}
