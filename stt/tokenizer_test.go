package stt

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type tokenizerFixtureEntry struct {
	Text    string `json:"text"`
	IDs     []int  `json:"ids"`
	Decoded string `json:"decoded"`
}

// TestTokenizerMatchesPython memverifikasi Encode/Decode Go menghasilkan
// hasil yg SAMA PERSIS dgn implementasi Python (HF transformers
// tokenization_gpt2.py algoritma resmi, di-generate dari
// /tmp/whisper-poc/gen_tokenizer_fixture.py — pakai modul `regex` Python
// yg mendukung \p{L}/\p{N}/lookahead penuh, jadi ground-truth yg valid
// utk pattern asli). Ini gerbang validasi WAJIB: BPE tokenizer custom rawan
// bug off-by-one/token-khusus yg SILENT (transkrip "jalan" tapi salah).
func TestTokenizerMatchesPython(t *testing.T) {
	b, err := os.ReadFile("testdata/tokenizer_fixture.json")
	if err != nil {
		t.Skipf("testdata/tokenizer_fixture.json tidak ada (%v)", err)
	}
	var fixtures []tokenizerFixtureEntry
	if err := json.Unmarshal(b, &fixtures); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}

	tok, err := LoadTokenizer("testdata")
	if err != nil {
		t.Fatalf("LoadTokenizer: %v", err)
	}

	for _, fx := range fixtures {
		t.Run(fx.Text, func(t *testing.T) {
			gotIDs := tok.Encode(fx.Text)
			if !reflect.DeepEqual(gotIDs, fx.IDs) {
				t.Errorf("Encode(%q):\n  got  %v\n  want %v", fx.Text, gotIDs, fx.IDs)
			}
			gotDecoded := tok.Decode(gotIDs, nil)
			if gotDecoded != fx.Decoded {
				t.Errorf("Decode round-trip(%q):\n  got  %q\n  want %q", fx.Text, gotDecoded, fx.Decoded)
			}
		})
	}
}

func TestLoadTokenizer_missingFiles(t *testing.T) {
	if _, err := LoadTokenizer("testdata/nonexistent"); err == nil {
		t.Fatal("dir tokenizer hilang seharusnya error, bukan panic/diam")
	}
}

func TestBytesToUnicode_roundTrip(t *testing.T) {
	enc := bytesToUnicode()
	dec := make(map[rune]byte, 256)
	for b, r := range enc {
		dec[r] = byte(b)
	}
	// Semua 256 nilai byte harus punya mapping unik & bisa dibalik.
	if len(dec) != 256 {
		t.Fatalf("byteDecoder harus punya 256 entri unik, dapat %d", len(dec))
	}
	for b := 0; b < 256; b++ {
		r := enc[b]
		if got := dec[r]; got != byte(b) {
			t.Errorf("byte %d -> rune %q -> byte %d, seharusnya round-trip ke %d", b, r, got, b)
		}
	}
}

func TestGpt2PreSplit_basic(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"hello", []string{"hello"}},
		{"hello world", []string{"hello", " world"}},
		{"don't", []string{"don", "'t"}},
		{"123 apples", []string{"123", " apples"}},
	}
	for _, c := range cases {
		got := gpt2PreSplit(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("gpt2PreSplit(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestGpt2PreSplit_whitespaceRuns(t *testing.T) {
	// Direplikasi dari perilaku Python `regex` module (lihat komentar
	// gpt2PreSplit di tokenizer.go): whitespace run N>=2 diikuti konten ->
	// (N-1) whitespace tersendiri + 1 spasi melebur ke konten berikutnya.
	cases := []struct {
		in   string
		want []string
	}{
		{"a  b", []string{"a", " ", " b"}},
		{"a b ", []string{"a", " b", " "}},
		{"hello   world", []string{"hello", "  ", " world"}},
		{"   leading", []string{"  ", " leading"}},
		{"trailing   ", []string{"trailing", "   "}},
	}
	for _, c := range cases {
		got := gpt2PreSplit(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("gpt2PreSplit(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
