// Package normalize memport src/lib/tts/normalize/* ke Go.
// Layer 1 (unicode, markup, punct) + Layer 2 (expand-id/en, loanwords).
package normalize

import (
	"regexp"

	"golang.org/x/text/unicode/norm"
)

// Port dari unicode.ts. Regex ditulis dengan escape \x{...} agar tidak menaruh
// karakter kontrol literal di source (yang bisa korup saat disalin antar editor).
var (
	controlC0    = regexp.MustCompile(`[\x{0000}-\x{0008}\x{000B}\x{000C}\x{000E}-\x{001F}]`)
	controlDEL   = regexp.MustCompile(`\x{007F}`)
	controlC1    = regexp.MustCompile(`[\x{0080}-\x{009F}]`)
	zeroWidth    = regexp.MustCompile(`[\x{200B}-\x{200F}\x{202A}-\x{202E}\x{2060}-\x{206F}\x{FEFF}]`)
	variationSel = regexp.MustCompile(`[\x{FE00}-\x{FE0F}]`)
	tagChars     = regexp.MustCompile(`[\x{E0000}-\x{E007F}]`)
	privateUse   = regexp.MustCompile(`[\x{E000}-\x{F8FF}]`)
	softHyphen   = regexp.MustCompile(`\x{00AD}`)
	nbsp         = regexp.MustCompile(`[\x{00A0}\x{202F}\x{2007}\x{2009}\x{200A}]`)
	tabChar      = regexp.MustCompile(`\t`)
)

// NormalizeUnicode: NFKC + hapus karakter kontrol/zero-width yang membingungkan tokenizer.
func NormalizeUnicode(text string) string {
	t := norm.NFKC.String(text)
	t = controlC0.ReplaceAllString(t, "")
	t = controlDEL.ReplaceAllString(t, "")
	t = controlC1.ReplaceAllString(t, "")
	t = zeroWidth.ReplaceAllString(t, "")
	t = variationSel.ReplaceAllString(t, "")
	t = tagChars.ReplaceAllString(t, "")
	t = privateUse.ReplaceAllString(t, "")
	t = softHyphen.ReplaceAllString(t, "")
	t = nbsp.ReplaceAllString(t, " ")
	t = tabChar.ReplaceAllString(t, " ")
	return t
}
