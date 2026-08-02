package normalize

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
)

// Port dari loanwords-id.ts + loanwords-defaults.ts.
// Versi Node membaca dictionary dari DB Postgres; CLI standalone tidak punya DB,
// jadi kita embed default (323 entri) langsung ke binary via go:embed.

//go:embed loanwords_data.json
var loanwordsJSON []byte

type loanwordData struct {
	Verbs    map[string]string `json:"verbs"`
	Nouns    map[string]string `json:"nouns"`
	Brands   map[string]string `json:"brands"`
	Acronyms map[string]string `json:"acronyms"`
}

type loanwordRegistry struct {
	lowercaseMap map[string]string
	acronymMap   map[string]string
	lowercaseRe  *regexp.Regexp
	acronymRe    *regexp.Regexp
}

var registry = compileLoanwords()

// buildVerbVariants: prefix/suffix morfologi Indonesia untuk verba serapan.
// Port persis dari buildVerbVariants di loanwords-id.ts.
func buildVerbVariants(base, repl string) [][2]string {
	return [][2]string{
		{base, repl},
		{"nge-" + base, "nge " + repl},
		{"nge" + base, "nge" + repl},
		{"di-" + base, "di " + repl},
		{"di" + base, "di" + repl},
		{"me-" + base, "me " + repl},
		{"men" + base, "men" + repl},
		{"pe-" + base, "pe " + repl},
		{"peng" + base, "peng" + repl},
		{base + "-nya", repl + " nya"},
		{base + "nya", repl + "nya"},
		{base + "-an", repl + " an"},
		{base + "an", repl + "an"},
	}
}

func compileLoanwords() *loanwordRegistry {
	var data loanwordData
	if err := json.Unmarshal(loanwordsJSON, &data); err != nil {
		// Data di-embed & tervalidasi saat build; kalau gagal berarti bug build.
		panic("loanwords: invalid embedded data: " + err.Error())
	}

	lowercaseMap := make(map[string]string)
	acronymMap := make(map[string]string)

	for base, repl := range data.Verbs {
		for _, v := range buildVerbVariants(base, repl) {
			if _, exists := lowercaseMap[v[0]]; !exists {
				lowercaseMap[v[0]] = v[1]
			}
		}
	}
	for k, v := range data.Nouns {
		lowercaseMap[strings.ToLower(k)] = v
	}
	for k, v := range data.Brands {
		lowercaseMap[strings.ToLower(k)] = v
	}
	for k, v := range data.Acronyms {
		acronymMap[k] = v
	}

	return &loanwordRegistry{
		lowercaseMap: lowercaseMap,
		acronymMap:   acronymMap,
		lowercaseRe:  buildAltRegex(mapKeys(lowercaseMap), true),
		acronymRe:    buildAltRegex(mapKeys(acronymMap), false),
	}
}

// buildAltRegex membangun \b(a|b|c)\b terurut terpanjang-dulu. ci=case-insensitive.
func buildAltRegex(keys []string, ci bool) *regexp.Regexp {
	if len(keys) == 0 {
		return nil
	}
	sortSliceLongestFirst(keys)
	escaped := make([]string, len(keys))
	for i, k := range keys {
		escaped[i] = regexp.QuoteMeta(k)
	}
	prefix := `\b(`
	if ci {
		prefix = `(?i)\b(`
	}
	return regexp.MustCompile(prefix + strings.Join(escaped, "|") + `)\b`)
}

// ApplyLoanwordsID mengganti brand/verba/akronim serapan dengan ejaan fonetik.
func ApplyLoanwordsID(text string) string {
	r := registry
	t := text
	if r.acronymRe != nil {
		t = r.acronymRe.ReplaceAllStringFunc(t, func(m string) string {
			if v, ok := r.acronymMap[m]; ok {
				return v
			}
			return m
		})
	}
	if r.lowercaseRe != nil {
		t = r.lowercaseRe.ReplaceAllStringFunc(t, func(m string) string {
			if v, ok := r.lowercaseMap[strings.ToLower(m)]; ok {
				return v
			}
			return m
		})
	}
	return t
}

func mapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
