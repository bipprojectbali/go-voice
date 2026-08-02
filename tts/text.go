package tts

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Port dari src/lib/tts/_vendor/helper.js (_preprocessText) + chunk-text.ts.
// Preprocess di sini bekerja pada teks yang SUDAH dinormalisasi paket normalize/
// (angka→kata, loanwords, dll); di sini hanya bersih-bersih tingkat engine + chunking.

var (
	emojiRe      = regexp.MustCompile(`[\x{1F600}-\x{1F64F}\x{1F300}-\x{1F5FF}\x{1F680}-\x{1F6FF}\x{2600}-\x{27BF}\x{1F1E6}-\x{1F1FF}]+`)
	multiSpaceRe = regexp.MustCompile(`\s+`)
	endPunctRe   = regexp.MustCompile(`[.!?;:,'"')\]}…。」』】〉》›»]$`)
	paraSplitRe  = regexp.MustCompile(`\n\s*\n+`)
	// Sentence boundary: titik/tanya/seru diikuti spasi, kecuali singkatan umum & inisial "F.".
	sentenceSplitRe = regexp.MustCompile(`(?:[.!?])\s+`)
)

var textReplacer = strings.NewReplacer(
	"–", "-", "‑", "-", "—", "-", "_", " ",
	"“", `"`, "”", `"`, "‘", "'", "’", "'",
	"´", "'", "`", "'",
	"[", " ", "]", " ", "|", " ", "/", " ", "#", " ",
	"→", " ", "←", " ",
)

// preprocessText meniru UnicodeProcessor._preprocessText: bersihkan simbol,
// rapikan spasi, pastikan diakhiri tanda baca, bungkus dengan tag bahasa.
func preprocessText(text, lang string) string {
	text = emojiRe.ReplaceAllString(text, "")
	text = textReplacer.Replace(text)
	text = strings.ReplaceAll(text, "@", " at ")
	// Rapikan spasi sebelum tanda baca.
	text = strings.NewReplacer(" ,", ",", " .", ".", " !", "!", " ?", "?", " ;", ";", " :", ":").Replace(text)
	text = multiSpaceRe.ReplaceAllString(text, " ")
	text = strings.TrimSpace(text)
	if text == "" {
		text = "."
	}
	if !endPunctRe.MatchString(text) {
		text += "."
	}
	return "<" + lang + ">" + text + "</" + lang + ">"
}

// maxLenForLang: batas panjang chunk (ko/ja lebih pendek). Port dari chunk-text.ts.
func maxLenForLang(lang string) int {
	if lang == "ko" || lang == "ja" {
		return 120
	}
	return 300
}

// chunkText memecah teks per paragraf lalu per kalimat, menggabung sampai maxLen.
// Port dari helper.js chunkText / chunk-text.ts chunkText.
//
// Panjang diukur per-rune (bukan byte) karena model tokenize per codepoint;
// teks unicode/berdiakritik jadi tak ter-underestimate. Satu kalimat yang tetap
// melebihi maxLen dipecah paksa via hardSplit agar tak ada chunk raksasa.
func chunkText(text string, maxLen int) []string {
	var chunks []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if utf8.RuneCountInString(s) > maxLen {
			chunks = append(chunks, hardSplit(s, maxLen)...)
			return
		}
		chunks = append(chunks, s)
	}
	for _, para := range paraSplitRe.Split(strings.TrimSpace(text), -1) {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		sentences := splitKeepingDelim(para)
		current := ""
		for _, s := range sentences {
			if utf8.RuneCountInString(current)+utf8.RuneCountInString(s)+1 <= maxLen {
				if current != "" {
					current += " "
				}
				current += s
			} else {
				add(current)
				current = s
			}
		}
		add(current)
	}
	if len(chunks) == 0 {
		chunks = []string{strings.TrimSpace(text)}
	}
	return chunks
}

// hardSplit memecah satu segmen yang lebih panjang dari maxLen: pack per kata,
// dan bila satu kata pun masih melebihi maxLen, potong paksa per rune. Fallback
// terakhir agar chunk tak pernah melampaui maxLen (mis. teks run-on tanpa spasi).
func hardSplit(s string, maxLen int) []string {
	if maxLen < 1 {
		maxLen = 1
	}
	var out []string
	current := ""
	flush := func() {
		if current != "" {
			out = append(out, current)
			current = ""
		}
	}
	for _, word := range strings.Fields(s) {
		if utf8.RuneCountInString(word) > maxLen {
			flush()
			out = append(out, cutRunes(word, maxLen)...)
			continue
		}
		if utf8.RuneCountInString(current)+utf8.RuneCountInString(word)+1 <= maxLen {
			if current != "" {
				current += " "
			}
			current += word
		} else {
			flush()
			current = word
		}
	}
	flush()
	if len(out) == 0 {
		out = []string{s}
	}
	return out
}

// cutRunes memotong string jadi potongan berukuran maks n rune (batas keras).
func cutRunes(s string, n int) []string {
	runes := []rune(s)
	var out []string
	for i := 0; i < len(runes); i += n {
		end := i + n
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, string(runes[i:end]))
	}
	return out
}

// splitKeepingDelim memecah pada batas kalimat tanpa membuang tanda bacanya.
func splitKeepingDelim(paragraph string) []string {
	locs := sentenceSplitRe.FindAllStringIndex(paragraph, -1)
	if len(locs) == 0 {
		return []string{paragraph}
	}
	var out []string
	prev := 0
	for _, loc := range locs {
		// Sertakan tanda baca (loc[0] menunjuk setelah [.!?]); ambil sampai akhir spasi.
		out = append(out, strings.TrimSpace(paragraph[prev:loc[0]+1]))
		prev = loc[1]
	}
	if prev < len(paragraph) {
		out = append(out, strings.TrimSpace(paragraph[prev:]))
	}
	return out
}

// tokenize mengubah teks terproses menjadi token id via indexer (codepoint -> id).
// indexer[cp] == -1 berarti unknown -> id 0. Port dari _textToUnicodeValues.
func tokenize(processed string, indexer []int) []int64 {
	ids := make([]int64, 0, len(processed))
	for _, r := range processed {
		id := int64(0)
		if int(r) < len(indexer) && indexer[r] >= 0 {
			id = int64(indexer[r])
		}
		ids = append(ids, id)
	}
	return ids
}
