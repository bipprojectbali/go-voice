package normalize

import "strings"

// Level normalisasi. Port dari NormalizeLevel di index.ts.
type Level string

const (
	LevelNone  Level = "none"
	LevelPunct Level = "punct"
	LevelFull  Level = "full"
)

// Result: hasil + metadata langkah yang dijalankan.
type Result struct {
	Text         string
	Level        Level
	AppliedSteps []string
}

// Normalize menjalankan pipeline sesuai level & bahasa. Port dari normalizeText.
//
// Urutan (level=full, lang=id): markup -> unicode -> loanwords-id -> punct -> expand-id.
// loanwords WAJIB sebelum punct agar brand "WhatsApp" tak dipecah camelCase.
func Normalize(input string, level Level, lang string) Result {
	lang = strings.ToLower(lang)
	if level == "" {
		level = LevelPunct
	}
	if level == LevelNone {
		return Result{Text: input, Level: level}
	}

	var steps []string
	t := StripMarkup(input)
	steps = append(steps, "markup")
	t = NormalizeUnicode(t)
	steps = append(steps, "unicode")

	if level == LevelFull && lang == "id" {
		t = ApplyLoanwordsID(t)
		steps = append(steps, "loanwords-id")
	}

	amp := " dan "
	if lang == "en" {
		amp = " and "
	}
	t = NormalizePunct(t, amp)
	steps = append(steps, "punct")

	if level == LevelFull {
		switch lang {
		case "id":
			t = ExpandIndonesian(t)
			steps = append(steps, "expand-id")
		case "en":
			t = ExpandEnglish(t)
			steps = append(steps, "expand-en")
		}
	}

	return Result{Text: t, Level: level, AppliedSteps: steps}
}
