package normalize

import (
	"regexp"
	"strings"
)

// Port dari punct.ts: smart quotes, dashes, gap insertion, camelCase split,
// ampersand, number/letter glue, whitespace.

// Latin-aware upper/lower (Indonesia + Eropa). Sama dgn UPPER/LOWER di punct.ts.
const upperCls = `A-Z\x{00C0}-\x{00D6}\x{00D8}-\x{00DE}\x{0100}-\x{017E}`
const lowerCls = `a-z\x{00DF}-\x{00F6}\x{00F8}-\x{00FF}\x{0101}-\x{017F}`

var (
	smartQuoteDouble = regexp.MustCompile(`[“”„‟«»]`)
	smartQuoteSingle = regexp.MustCompile(`[‘’‚‛‹›]`)
	dashesUnify      = regexp.MustCompile(`[–—―‒]`)
	dashSpacing      = regexp.MustCompile(`\s*—\s*`)
	ellipsisRe       = regexp.MustCompile(`…`)
	repeatedDot      = regexp.MustCompile(`\.{4,}`)
	repeatedBang     = regexp.MustCompile(`!{2,}`)
	repeatedQuest    = regexp.MustCompile(`\?{2,}`)
	repeatedComma    = regexp.MustCompile(`,{2,}`)
	repeatedSemi     = regexp.MustCompile(`;{2,}`)
	repeatedColon    = regexp.MustCompile(`:{2,}`)
	punctNoSpace     = regexp.MustCompile(`([.!?:;,])([` + upperCls + `])`)
	camelMerge       = regexp.MustCompile(`([` + lowerCls + `])([` + upperCls + `][` + lowerCls + `])`)
	ampersand        = regexp.MustCompile(`\s*&\s*`)
	numLetterGlue    = regexp.MustCompile(`(\d)([` + lowerCls + upperCls + `])`)
	letterNumGlue    = regexp.MustCompile(`([` + lowerCls + upperCls + `]{2,})(\d{2,})`)
	collapseSpace    = regexp.MustCompile(`[ \t]{2,}`)
	spaceBeforePunct = regexp.MustCompile(`\s+([,.!?;:])`)
	// Tangkap 1 char sebelum tanda baca agar bisa deteksi pemisah angka (15.000).
	spaceAfterMiss = regexp.MustCompile(`(\d?)([.!?,;:])(\S)`)
	newlinesRe     = regexp.MustCompile(`\r\n?|\r`)
	multiNewline   = regexp.MustCompile(`\n{3,}`)
	trimLine       = regexp.MustCompile(`(?m)^[ \t]+|[ \t]+$`)
	nextIsPunct    = regexp.MustCompile(`[.!?,;:)\]"']`)
	endTerminator  = regexp.MustCompile(`[.!?]$`)
)

// NormalizePunct merapikan tanda baca. expandAmp: ganti "&" (mis. " dan " / " and ").
func NormalizePunct(text, expandAmp string) string {
	t := text

	t = smartQuoteDouble.ReplaceAllString(t, `"`)
	t = smartQuoteSingle.ReplaceAllString(t, "'")
	t = dashesUnify.ReplaceAllString(t, "—")
	t = dashSpacing.ReplaceAllString(t, " — ")
	t = ellipsisRe.ReplaceAllString(t, "...")
	t = repeatedDot.ReplaceAllString(t, "...")
	t = repeatedBang.ReplaceAllString(t, "!")
	t = repeatedQuest.ReplaceAllString(t, "?")
	t = repeatedComma.ReplaceAllString(t, ",")
	t = repeatedSemi.ReplaceAllString(t, ";")
	t = repeatedColon.ReplaceAllString(t, ":")

	// Gap insertion + camelCase split
	t = punctNoSpace.ReplaceAllString(t, "$1 $2")
	t = camelMerge.ReplaceAllString(t, "$1 $2")

	if expandAmp != "" {
		t = ampersand.ReplaceAllString(t, expandAmp)
	}

	t = numLetterGlue.ReplaceAllString(t, "$1 $2")
	t = letterNumGlue.ReplaceAllString(t, "$1 $2")

	t = newlinesRe.ReplaceAllString(t, "\n")
	t = multiNewline.ReplaceAllString(t, "\n\n")
	t = trimLine.ReplaceAllString(t, "")

	// Sisipkan spasi setelah tanda baca, kecuali (a) diikuti tanda baca lain, atau
	// (b) merupakan pemisah ribuan/desimal di dalam angka (15.000, 3,14) — memecah
	// angka di sini merusak pembacaan currency/number di layer expand berikutnya.
	t = spaceAfterMiss.ReplaceAllStringFunc(t, func(m string) string {
		sub := spaceAfterMiss.FindStringSubmatch(m)
		if len(sub) < 4 {
			return m
		}
		prevDigit, punct, next := sub[1], sub[2], sub[3]
		// Pemisah di dalam angka/waktu: digit.digit (ribuan), digit,digit (desimal),
		// digit:digit (jam). Memecahnya merusak pembacaan number/time di expand.
		if prevDigit != "" && (punct == "." || punct == "," || punct == ":") && next[0] >= '0' && next[0] <= '9' {
			return m
		}
		if nextIsPunct.MatchString(next) {
			return m
		}
		return prevDigit + punct + " " + next
	})

	t = spaceBeforePunct.ReplaceAllString(t, "$1")
	t = collapseSpace.ReplaceAllString(t, " ")
	t = strings.TrimSpace(t)

	if t != "" && !endTerminator.MatchString(t) {
		t += "."
	}
	return t
}
