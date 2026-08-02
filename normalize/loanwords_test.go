package normalize

import (
	"strings"
	"testing"
)

func TestApplyLoanwordsID_brand(t *testing.T) {
	got := ApplyLoanwordsID("buka whatsapp sekarang")
	if strings.Contains(got, "whatsapp") {
		t.Fatalf("brand not respelled: %q", got)
	}
	if !strings.Contains(got, "watsap") {
		t.Fatalf("expected phonetic 'watsap': %q", got)
	}
}

func TestApplyLoanwordsID_caseInsensitive(t *testing.T) {
	got := ApplyLoanwordsID("buka WhatsApp")
	if strings.Contains(strings.ToLower(got), "whatsapp") {
		t.Fatalf("brand not respelled (case-insensitive): %q", got)
	}
}

func TestApplyLoanwordsID_acronymCaseSensitive(t *testing.T) {
	got := ApplyLoanwordsID("panggil API itu")
	if strings.Contains(got, "API") {
		t.Fatalf("acronym not respelled: %q", got)
	}
	if !strings.Contains(got, "ei pi ai") {
		t.Fatalf("expected 'ei pi ai': %q", got)
	}
}

func TestApplyLoanwordsID_verbVariant(t *testing.T) {
	got := ApplyLoanwordsID("mau didownload dulu")
	if strings.Contains(got, "download") {
		t.Fatalf("verb variant not respelled: %q", got)
	}
}

func TestApplyLoanwordsID_wordBoundary(t *testing.T) {
	// 'grab' brand -> greb, tapi jangan ubah substring di kata lain.
	got := ApplyLoanwordsID("naik grab")
	if !strings.Contains(got, "greb") {
		t.Fatalf("expected 'greb': %q", got)
	}
}

func TestApplyLoanwordsID_leavesNormalWords(t *testing.T) {
	got := ApplyLoanwordsID("saya makan nasi goreng")
	if got != "saya makan nasi goreng" {
		t.Fatalf("normal Indonesian words should be untouched: %q", got)
	}
}

func TestLoanwordRegistry_loaded(t *testing.T) {
	if len(registry.lowercaseMap) == 0 {
		t.Fatal("lowercase map empty — embed failed")
	}
	if len(registry.acronymMap) == 0 {
		t.Fatal("acronym map empty — embed failed")
	}
}
