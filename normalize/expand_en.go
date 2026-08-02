package normalize

import (
	"regexp"
	"strconv"
	"strings"
)

// Port dari expand-en.ts.

var (
	onesEN  = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
	teensEN = []string{"ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen",
		"sixteen", "seventeen", "eighteen", "nineteen"}
	tensEN = []string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}
)

type scaleEN struct {
	value int64
	name  string
}

var scalesEN = []scaleEN{
	{1_000_000_000_000, "trillion"},
	{1_000_000_000, "billion"},
	{1_000_000, "million"},
	{1_000, "thousand"},
	{100, "hundred"},
}

func intToWordsEN(n int64) string {
	if n == 0 {
		return "zero"
	}
	if n < 0 {
		return "minus " + intToWordsEN(-n)
	}
	if n < 10 {
		return onesEN[n]
	}
	if n < 20 {
		return teensEN[n-10]
	}
	if n < 100 {
		tv := n / 10
		ov := n % 10
		if ov == 0 {
			return tensEN[tv]
		}
		return tensEN[tv] + "-" + onesEN[ov]
	}
	for _, s := range scalesEN {
		if n >= s.value {
			top := n / s.value
			rest := n % s.value
			if rest == 0 {
				return intToWordsEN(top) + " " + s.name
			}
			return intToWordsEN(top) + " " + s.name + " " + intToWordsEN(rest)
		}
	}
	return strconv.FormatInt(n, 10)
}

func readNumberEN(raw string) string {
	cleaned := strings.NewReplacer(",", "", "_", "", " ", "").Replace(raw)
	if !cleanNumberEN.MatchString(cleaned) {
		return spellDigitsEN(raw)
	}
	parts := strings.SplitN(cleaned, ".", 2)
	intN, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return raw
	}
	result := intToWordsEN(intN)
	if len(parts) == 2 && parts[1] != "" {
		result += " point " + spellDigitsEN(parts[1])
	}
	return result
}

func spellDigitsEN(s string) string {
	var out []string
	for _, c := range s {
		if c >= '0' && c <= '9' {
			out = append(out, onesEN[c-'0'])
		} else {
			out = append(out, string(c))
		}
	}
	return strings.Join(out, " ")
}

var monthsEN = map[string]string{
	"01": "January", "02": "February", "03": "March", "04": "April",
	"05": "May", "06": "June", "07": "July", "08": "August",
	"09": "September", "10": "October", "11": "November", "12": "December",
}

// Abbreviations EN: banyak yg mengandung titik, jadi bukan whole-word \b\b.
// Port: escape lalu match dgn \b<escaped> (prefix boundary saja, spt di JS).
var abbreviationsEN = map[string]string{
	"Mr.": "Mister", "Mrs.": "Misses", "Ms.": "Miss", "Dr.": "Doctor",
	"Prof.": "Professor", "St.": "Saint", "Jr.": "Junior", "Sr.": "Senior",
	"etc.": "et cetera", "e.g.": "for example", "i.e.": "that is",
	"vs": "versus", "Inc.": "Incorporated", "Ltd.": "Limited",
	"Co.": "Company", "Corp.": "Corporation", "Ave.": "Avenue", "Blvd.": "Boulevard",
}

var spellLettersEN = map[string]string{
	"US": "U S", "UK": "U K", "EU": "E U", "UN": "U N", "NATO": "N A T O",
	"FBI": "F B I", "CIA": "C I A", "CEO": "C E O", "CTO": "C T O", "API": "A P I",
}

var (
	cleanNumberEN = regexp.MustCompile(`^-?\d+(?:\.\d+)?$`)
	currencyUSD   = regexp.MustCompile(`\$\s?([\d.,]+)`)
	currencyEUR   = regexp.MustCompile(`€\s?([\d.,]+)`)
	currencyGBP   = regexp.MustCompile(`£\s?([\d.,]+)`)
	percentEN     = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*%`)
	timeHMSEN     = regexp.MustCompile(`\b([01]?\d|2[0-3]):([0-5]\d)(?::([0-5]\d))?\b`)
	dateMDYEN     = regexp.MustCompile(`\b(0?[1-9]|1[0-2])[/-](0?[1-9]|[12]\d|3[01])[/-](\d{4})\b`)
	numberEN      = regexp.MustCompile(`\b\d{1,3}(?:,\d{3})*(?:\.\d+)?\b|\b\d+(?:\.\d+)?\b`)
	degreeEN      = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*°\s*([CFK])\b`)
)

// ExpandEnglish: expand angka/simbol/singkatan jadi kata Inggris.
func ExpandEnglish(text string) string {
	t := text

	t = replaceCurrencyEN(t, currencyUSD, "dollars")
	t = replaceCurrencyEN(t, currencyEUR, "euros")
	t = replaceCurrencyEN(t, currencyGBP, "pounds")

	t = percentEN.ReplaceAllStringFunc(t, func(m string) string {
		return readNumberEN(percentEN.FindStringSubmatch(m)[1]) + " percent"
	})

	t = degreeEN.ReplaceAllStringFunc(t, func(m string) string {
		sub := degreeEN.FindStringSubmatch(m)
		return readNumberEN(sub[1]) + " degrees " + degreeUnit(sub[2])
	})

	t = dateMDYEN.ReplaceAllStringFunc(t, func(m string) string {
		sub := dateMDYEN.FindStringSubmatch(m)
		monthKey := padZero(sub[1])
		month, ok := monthsEN[monthKey]
		if !ok {
			month = sub[1]
		}
		return month + " " + sub[2] + ", " + sub[3]
	})

	t = timeHMSEN.ReplaceAllStringFunc(t, func(m string) string {
		sub := timeHMSEN.FindStringSubmatch(m)
		hh := readNumberEN(sub[1])
		mm := readNumberEN(sub[2])
		if sub[3] != "" {
			return hh + " " + mm + " " + readNumberEN(sub[3])
		}
		if mins, _ := strconv.Atoi(sub[2]); mins == 0 {
			return hh + " o'clock"
		}
		return hh + " " + mm
	})

	for _, abbr := range sortedKeys(abbreviationsEN) {
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(abbr))
		t = re.ReplaceAllString(t, abbreviationsEN[abbr])
	}
	for _, acr := range sortedKeys(spellLettersEN) {
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(acr) + `\b`)
		t = re.ReplaceAllString(t, spellLettersEN[acr])
	}

	t = autoAcronymUpr.ReplaceAllStringFunc(t, func(acr string) string {
		var parts []string
		for _, c := range acr {
			parts = append(parts, string(c))
		}
		return strings.Join(parts, " ")
	})

	t = numberEN.ReplaceAllStringFunc(t, readNumberEN)

	return t
}

func replaceCurrencyEN(t string, re *regexp.Regexp, unit string) string {
	return re.ReplaceAllStringFunc(t, func(m string) string {
		return readNumberEN(re.FindStringSubmatch(m)[1]) + " " + unit
	})
}
