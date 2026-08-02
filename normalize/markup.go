package normalize

import (
	"regexp"
	"strconv"
	"strings"
)

// Port dari markup.ts: strip HTML, markdown, URL, email, emoji, simbol noise.

var (
	htmlTag       = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
	htmlEntityNum = regexp.MustCompile(`(?i)&#x?([0-9a-f]+);`)
	mdCodeFence   = regexp.MustCompile("(?s)```.*?```")
	mdInlineCode  = regexp.MustCompile("`([^`]+)`")
	mdImage       = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	mdLink        = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	mdBoldStar    = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	mdBoldUnder   = regexp.MustCompile(`__([^_]+)__`)
	mdItalicStar  = regexp.MustCompile(`\*([^*]+)\*`)
	mdItalicUnder = regexp.MustCompile(`_([^_]+)_`)
	mdStrike      = regexp.MustCompile(`~~([^~]+)~~`)
	mdHeading     = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	mdHR          = regexp.MustCompile(`(?m)^[-_*]{3,}$`)
	mdBlockquote  = regexp.MustCompile(`(?m)^>\s?`)
	mdListItem    = regexp.MustCompile(`(?m)^[\s]*[-*+]\s+`)
	mdOrderedItem = regexp.MustCompile(`(?m)^[\s]*\d+\.\s+`)
	urlRe         = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>"]+`)
	emailRe       = regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`)
	noiseSymbols  = regexp.MustCompile(`[∑∏∫∂∇∞≈≠≤≥±÷×→←↑↓⇒⇐⇔]`)
	bulletMarkers = regexp.MustCompile(`[•·○●▪▫◦‣⁃]`)
	emojiMisc     = regexp.MustCompile(`[\x{1F300}-\x{1F9FF}\x{1FA70}-\x{1FAFF}\x{2600}-\x{27BF}\x{2300}-\x{23FF}\x{2B00}-\x{2BFF}\x{1F1E6}-\x{1F1FF}]`)
)

var htmlEntities = map[string]string{
	"&amp;": "&", "&lt;": "<", "&gt;": ">", "&quot;": `"`, "&apos;": "'",
	"&nbsp;": " ", "&hellip;": "...", "&mdash;": "—", "&ndash;": "–",
	"&laquo;": `"`, "&raquo;": `"`, "&lsquo;": "'", "&rsquo;": "'",
	"&ldquo;": `"`, "&rdquo;": `"`,
}

// StripMarkup menghapus markup & noise. url/email diganti placeholder Indonesia.
func StripMarkup(text string) string {
	t := text

	// Markdown (code fence dulu)
	t = mdCodeFence.ReplaceAllString(t, " ")
	t = mdInlineCode.ReplaceAllString(t, "$1")
	t = mdImage.ReplaceAllString(t, " ")
	t = mdLink.ReplaceAllString(t, "$1")
	t = mdBoldStar.ReplaceAllString(t, "$1")
	t = mdBoldUnder.ReplaceAllString(t, "$1")
	t = mdItalicStar.ReplaceAllString(t, "$1")
	t = mdItalicUnder.ReplaceAllString(t, "$1")
	t = mdStrike.ReplaceAllString(t, "$1")
	t = mdHeading.ReplaceAllString(t, "")
	t = mdHR.ReplaceAllString(t, "")
	t = mdBlockquote.ReplaceAllString(t, "")
	t = mdListItem.ReplaceAllString(t, "")
	t = mdOrderedItem.ReplaceAllString(t, "")

	// HTML
	t = htmlTag.ReplaceAllString(t, " ")
	for entity, char := range htmlEntities {
		t = strings.ReplaceAll(t, entity, char)
	}
	t = htmlEntityNum.ReplaceAllStringFunc(t, decodeHTMLEntity)

	// URL & email
	t = urlRe.ReplaceAllString(t, " tautan ")
	t = emailRe.ReplaceAllString(t, " surel ")

	// Emoji, noise, bullet
	t = emojiMisc.ReplaceAllString(t, "")
	t = noiseSymbols.ReplaceAllString(t, " ")
	t = bulletMarkers.ReplaceAllString(t, " ")

	return t
}

func decodeHTMLEntity(m string) string {
	sub := htmlEntityNum.FindStringSubmatch(m)
	if len(sub) < 2 {
		return ""
	}
	code := sub[1]
	var n int64
	var err error
	if strings.HasPrefix(strings.ToLower(code), "x") {
		n, err = strconv.ParseInt(code[1:], 16, 32)
	} else {
		n, err = strconv.ParseInt(code, 10, 32)
	}
	if err != nil || n <= 0 || n >= 0x110000 {
		return ""
	}
	return string(rune(n))
}
