package normalize

import (
	"strings"
	"testing"
)

func TestIntToWordsID(t *testing.T) {
	cases := map[int64]string{
		0:       "nol",
		7:       "tujuh",
		11:      "sebelas",
		15:      "lima belas",
		20:      "dua puluh",
		25:      "dua puluh lima",
		100:     "seratus",
		123:     "seratus dua puluh tiga",
		1000:    "seribu",
		1500:    "seribu lima ratus",
		2026:    "dua ribu dua puluh enam",
		1000000: "satu juta",
	}
	for n, want := range cases {
		if got := intToWordsID(n); got != want {
			t.Errorf("intToWordsID(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestReadNumberID_thousandSep(t *testing.T) {
	got := readNumberID("1.500.000")
	if got != "satu juta lima ratus ribu" {
		t.Fatalf("got %q", got)
	}
}

func TestReadNumberID_decimal(t *testing.T) {
	got := readNumberID("3,14")
	if !strings.Contains(got, "koma") || !strings.Contains(got, "satu empat") {
		t.Fatalf("decimal not read correctly: %q", got)
	}
}

func TestExpandID_currency(t *testing.T) {
	got := ExpandIndonesian("Harga Rp1.500.000")
	if !strings.Contains(got, "rupiah") {
		t.Fatalf("currency not expanded: %q", got)
	}
	if strings.Contains(got, "1.500") {
		t.Fatalf("digits still present: %q", got)
	}
}

func TestExpandID_percent(t *testing.T) {
	got := ExpandIndonesian("Diskon 25%")
	if !strings.Contains(got, "dua puluh lima persen") {
		t.Fatalf("percent not expanded: %q", got)
	}
}

func TestExpandID_degree(t *testing.T) {
	got := ExpandIndonesian("Suhu 30°C")
	if !strings.Contains(got, "tiga puluh derajat celsius") {
		t.Fatalf("degree not expanded: %q", got)
	}
}

func TestExpandID_date(t *testing.T) {
	got := ExpandIndonesian("16/05/2026")
	if !strings.Contains(got, "Mei") {
		t.Fatalf("date month not expanded: %q", got)
	}
}

func TestExpandID_abbreviation(t *testing.T) {
	got := ExpandIndonesian("buku dll")
	if !strings.Contains(got, "dan lain-lain") {
		t.Fatalf("abbreviation not expanded: %q", got)
	}
}

func TestExpandID_thousandSepCurrency(t *testing.T) {
	// Regresi: Rp15.000.000 harus jadi "lima belas juta rupiah",
	// bukan "lima belas rupiah nol nol" (bug pemisah ribuan yang dipecah punct).
	got := Normalize("Harga Rp15.000.000", LevelFull, "id")
	if !strings.Contains(got.Text, "lima belas juta rupiah") {
		t.Fatalf("thousand-separated currency broken: %q", got.Text)
	}
}

func TestExpandID_timeNotSplit(t *testing.T) {
	// Regresi: 08:30 harus jadi "delapan lewat tiga puluh",
	// bukan "delapan: tiga puluh" (titik dua dipecah oleh punct).
	got := Normalize("Jam 08:30", LevelFull, "id")
	if strings.Contains(got.Text, ":") {
		t.Fatalf("time colon leaked: %q", got.Text)
	}
	if !strings.Contains(got.Text, "delapan lewat tiga puluh") {
		t.Fatalf("time not read correctly: %q", got.Text)
	}
}

func TestExpandID_standaloneNumber(t *testing.T) {
	got := ExpandIndonesian("ada 123 orang")
	if !strings.Contains(got, "seratus dua puluh tiga") {
		t.Fatalf("standalone number not expanded: %q", got)
	}
}

func TestIntToWordsEN(t *testing.T) {
	cases := map[int64]string{
		0:    "zero",
		7:    "seven",
		13:   "thirteen",
		25:   "twenty-five",
		100:  "one hundred",
		123:  "one hundred twenty-three",
		2026: "two thousand twenty-six",
	}
	for n, want := range cases {
		if got := intToWordsEN(n); got != want {
			t.Errorf("intToWordsEN(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestExpandEN_currency(t *testing.T) {
	got := ExpandEnglish("Price $1,500")
	if !strings.Contains(got, "dollars") {
		t.Fatalf("currency not expanded: %q", got)
	}
}

func TestExpandEN_percent(t *testing.T) {
	got := ExpandEnglish("25% off")
	if !strings.Contains(got, "twenty-five percent") {
		t.Fatalf("percent not expanded: %q", got)
	}
}

func TestSortedKeys_longestFirst(t *testing.T) {
	m := map[string]string{"a": "1", "abc": "2", "ab": "3"}
	got := sortedKeys(m)
	if got[0] != "abc" || got[2] != "a" {
		t.Fatalf("expected longest-first, got %v", got)
	}
}
