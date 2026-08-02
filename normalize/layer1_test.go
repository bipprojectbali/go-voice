package normalize

import (
	"strings"
	"testing"
)

func TestNormalizeUnicode_stripsZeroWidth(t *testing.T) {
	got := NormalizeUnicode("ha​lo") // zero-width space
	if got != "halo" {
		t.Fatalf("expected halo, got %q", got)
	}
}

func TestNormalizeUnicode_nbspToSpace(t *testing.T) {
	got := NormalizeUnicode("a b")
	if got != "a b" {
		t.Fatalf("expected 'a b', got %q", got)
	}
}

func TestStripMarkup_removesHTML(t *testing.T) {
	got := StripMarkup("<b>halo</b> dunia")
	if strings.Contains(got, "<b>") {
		t.Fatalf("html tag not stripped: %q", got)
	}
	if !strings.Contains(got, "halo") {
		t.Fatalf("content lost: %q", got)
	}
}

func TestStripMarkup_markdownLink(t *testing.T) {
	got := StripMarkup("lihat [situs kami](https://x.com)")
	if !strings.Contains(got, "situs kami") {
		t.Fatalf("link text lost: %q", got)
	}
	if strings.Contains(got, "https") {
		t.Fatalf("url not stripped: %q", got)
	}
}

func TestStripMarkup_urlPlaceholder(t *testing.T) {
	got := StripMarkup("kunjungi https://example.com sekarang")
	if strings.Contains(got, "example.com") {
		t.Fatalf("url should be replaced: %q", got)
	}
	if !strings.Contains(got, "tautan") {
		t.Fatalf("expected 'tautan' placeholder: %q", got)
	}
}

func TestStripMarkup_htmlEntity(t *testing.T) {
	got := StripMarkup("A &amp; B")
	if !strings.Contains(got, "A & B") {
		t.Fatalf("entity not decoded: %q", got)
	}
}

func TestNormalizePunct_smartQuotes(t *testing.T) {
	got := NormalizePunct("“halo”", " dan ")
	if strings.ContainsAny(got, "“”") {
		t.Fatalf("smart quotes not normalized: %q", got)
	}
}

func TestNormalizePunct_camelSplit(t *testing.T) {
	got := NormalizePunct("InternasionalHasil", " dan ")
	if !strings.Contains(got, "Internasional Hasil") {
		t.Fatalf("camelCase not split: %q", got)
	}
}

func TestNormalizePunct_ampersand(t *testing.T) {
	got := NormalizePunct("A & B", " dan ")
	if !strings.Contains(got, "A dan B") {
		t.Fatalf("ampersand not expanded: %q", got)
	}
}

func TestNormalizePunct_gapAfterColon(t *testing.T) {
	got := NormalizePunct("2026:Konflik", " dan ")
	if !strings.Contains(got, "2026: Konflik") {
		t.Fatalf("gap not inserted: %q", got)
	}
}

func TestNormalizePunct_ensureTerminator(t *testing.T) {
	got := NormalizePunct("halo dunia", " dan ")
	if !strings.HasSuffix(got, ".") {
		t.Fatalf("terminator not added: %q", got)
	}
}

func TestNormalizePunct_collapseRepeated(t *testing.T) {
	got := NormalizePunct("apa??? benar!!!", " dan ")
	if strings.Contains(got, "??") || strings.Contains(got, "!!") {
		t.Fatalf("repeated punct not collapsed: %q", got)
	}
}
