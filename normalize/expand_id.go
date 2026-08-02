package normalize

import (
	"regexp"
	"strconv"
	"strings"
)

// Port dari expand-id.ts: angka->kata, mata uang, persen, waktu, tanggal, singkatan.

var digitWordID = []string{"nol", "satu", "dua", "tiga", "empat", "lima", "enam", "tujuh", "delapan", "sembilan"}

// intToWordsID mengubah bilangan bulat jadi kata Indonesia. Port intToWordsId.
func intToWordsID(n int64) string {
	if n == 0 {
		return "nol"
	}
	if n < 0 {
		return "minus " + intToWordsID(-n)
	}
	if n < 10 {
		return digitWordID[n]
	}
	if n == 10 {
		return "sepuluh"
	}
	if n == 11 {
		return "sebelas"
	}
	if n < 20 {
		return digitWordID[n-10] + " belas"
	}
	if n < 100 {
		tens := n / 10
		ones := n % 10
		if ones == 0 {
			return digitWordID[tens] + " puluh"
		}
		return digitWordID[tens] + " puluh " + digitWordID[ones]
	}
	if n < 200 {
		rest := n - 100
		if rest == 0 {
			return "seratus"
		}
		return "seratus " + intToWordsID(rest)
	}
	if n < 1000 {
		hundreds := n / 100
		rest := n % 100
		if rest == 0 {
			return digitWordID[hundreds] + " ratus"
		}
		return digitWordID[hundreds] + " ratus " + intToWordsID(rest)
	}
	if n < 2000 {
		rest := n - 1000
		if rest == 0 {
			return "seribu"
		}
		return "seribu " + intToWordsID(rest)
	}
	if n < 1_000_000 {
		return scaleWordID(n, 1000, "ribu")
	}
	if n < 1_000_000_000 {
		return scaleWordID(n, 1_000_000, "juta")
	}
	if n < 1_000_000_000_000 {
		return scaleWordID(n, 1_000_000_000, "miliar")
	}
	return scaleWordID(n, 1_000_000_000_000, "triliun")
}

func scaleWordID(n, scale int64, name string) string {
	top := n / scale
	rest := n % scale
	if rest == 0 {
		return intToWordsID(top) + " " + name
	}
	return intToWordsID(top) + " " + name + " " + intToWordsID(rest)
}

// readNumberID membaca string angka (dgn pemisah ribuan / desimal koma).
func readNumberID(raw string) string {
	cleaned := strings.NewReplacer(".", "", " ", "", "_", "").Replace(raw)
	if !cleanNumberID.MatchString(cleaned) {
		return spellDigitsID(raw)
	}
	parts := strings.SplitN(cleaned, ",", 2)
	intN, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return raw
	}
	result := intToWordsID(intN)
	if len(parts) == 2 && parts[1] != "" {
		result += " koma " + spellDigitsID(parts[1])
	}
	return result
}

func spellDigitsID(s string) string {
	var out []string
	for _, c := range s {
		if c >= '0' && c <= '9' {
			out = append(out, digitWordID[c-'0'])
		} else {
			out = append(out, string(c))
		}
	}
	return strings.Join(out, " ")
}

var monthsID = map[string]string{
	"01": "Januari", "02": "Februari", "03": "Maret", "04": "April",
	"05": "Mei", "06": "Juni", "07": "Juli", "08": "Agustus",
	"09": "September", "10": "Oktober", "11": "November", "12": "Desember",
}

// Abbreviation & acronym: urutan tak penting krn whole-word, tapi kita simpan
// map + iterasi deterministik agar hasil stabil.
var abbreviationsID = map[string]string{
	"dll": "dan lain-lain", "dsb": "dan sebagainya", "dst": "dan seterusnya",
	"yg": "yang", "dgn": "dengan", "tdk": "tidak", "krn": "karena",
	"utk": "untuk", "spt": "seperti", "thd": "terhadap", "sbg": "sebagai",
	"pd": "pada", "sd": "sampai dengan", "tsb": "tersebut", "hlm": "halaman",
	"jl": "jalan", "no": "nomor", "rt": "er te", "rw": "er we",
	"Rp": "rupiah", "WIB": "waktu Indonesia barat",
	"WITA": "waktu Indonesia tengah", "WIT": "waktu Indonesia timur",
}

var spellLettersID = map[string]string{
	"AS": "A S", "MK": "em ka", "JPU": "je pe u", "UU": "u u",
	"IKN": "i ka en", "MSCI": "em es se i", "TNI": "te en i",
	"BMKG": "be em ka ge", "KPK": "ka pe ka", "RI": "er i",
	"DPR": "de pe er", "MPR": "em pe er",
}

var (
	cleanNumberID  = regexp.MustCompile(`^-?\d+(?:,\d+)?$`)
	currencyRp     = regexp.MustCompile(`\bRp\s?([\d.,]+)\b`)
	percentID      = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s*%`)
	timeHMSID      = regexp.MustCompile(`\b([01]?\d|2[0-3]):([0-5]\d)(?::([0-5]\d))?\b`)
	dateDMYID      = regexp.MustCompile(`\b(0?[1-9]|[12]\d|3[01])[/-](0?[1-9]|1[0-2])[/-](\d{4})\b`)
	numberID       = regexp.MustCompile(`\b\d{1,3}(?:[.\s]\d{3})*(?:,\d+)?\b|\b\d+(?:,\d+)?\b`)
	degreeID       = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s*°\s*([CFK])\b`)
	autoAcronymUpr = regexp.MustCompile(`\b[A-Z]{2,5}\b`)
)

// ExpandIndonesian: expand angka/simbol/singkatan jadi kata Indonesia.
func ExpandIndonesian(text string) string {
	t := text

	t = currencyRp.ReplaceAllStringFunc(t, func(m string) string {
		num := currencyRp.FindStringSubmatch(m)[1]
		return readNumberID(num) + " rupiah"
	})

	t = percentID.ReplaceAllStringFunc(t, func(m string) string {
		num := percentID.FindStringSubmatch(m)[1]
		return readNumberID(num) + " persen"
	})

	t = degreeID.ReplaceAllStringFunc(t, func(m string) string {
		sub := degreeID.FindStringSubmatch(m)
		u := degreeUnit(sub[2])
		return readNumberID(sub[1]) + " derajat " + u
	})

	t = dateDMYID.ReplaceAllStringFunc(t, func(m string) string {
		sub := dateDMYID.FindStringSubmatch(m)
		monthKey := padZero(sub[2])
		month, ok := monthsID[monthKey]
		if !ok {
			month = sub[2]
		}
		return sub[1] + " " + month + " " + sub[3]
	})

	t = timeHMSID.ReplaceAllStringFunc(t, func(m string) string {
		sub := timeHMSID.FindStringSubmatch(m)
		hh := readNumberID(sub[1])
		mm := readNumberID(sub[2])
		if sub[3] != "" {
			return hh + " " + mm + " " + readNumberID(sub[3])
		}
		if mins, _ := strconv.Atoi(sub[2]); mins == 0 {
			return hh + " tepat"
		}
		return hh + " lewat " + mm
	})

	// Abbreviation (word-boundary, optional trailing dot). Deterministik via key terurut.
	for _, abbr := range sortedKeys(abbreviationsID) {
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(abbr) + `\b\.?`)
		t = re.ReplaceAllString(t, abbreviationsID[abbr])
	}
	for _, acr := range sortedKeys(spellLettersID) {
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(acr) + `\b`)
		t = re.ReplaceAllString(t, spellLettersID[acr])
	}

	// Auto-spell akronim 2-5 huruf kapital sisa.
	t = autoAcronymUpr.ReplaceAllStringFunc(t, func(acr string) string {
		var parts []string
		for _, c := range acr {
			parts = append(parts, strings.ToLower(string(c)))
		}
		return strings.Join(parts, " ")
	})

	// Angka berdiri sendiri.
	t = numberID.ReplaceAllStringFunc(t, readNumberID)

	return t
}

func degreeUnit(u string) string {
	switch u {
	case "C":
		return "celsius"
	case "F":
		return "fahrenheit"
	default:
		return "kelvin"
	}
}

func padZero(s string) string {
	if len(s) == 1 {
		return "0" + s
	}
	return s
}
