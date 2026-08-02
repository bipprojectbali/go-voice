package normalize

import (
	"strings"
	"testing"
)

func TestNormalize_noneReturnsInput(t *testing.T) {
	in := "Halo 123 dunia"
	got := Normalize(in, LevelNone, "id")
	if got.Text != in {
		t.Fatalf("level none should return input unchanged: %q", got.Text)
	}
}

func TestNormalize_fullExpandsNumbers(t *testing.T) {
	got := Normalize("ada 123 orang", LevelFull, "id")
	if !strings.Contains(got.Text, "seratus dua puluh tiga") {
		t.Fatalf("full should expand numbers: %q", got.Text)
	}
}

func TestNormalize_punctDoesNotExpandNumbers(t *testing.T) {
	got := Normalize("ada 123 orang", LevelPunct, "id")
	if strings.Contains(got.Text, "seratus") {
		t.Fatalf("punct should NOT expand numbers: %q", got.Text)
	}
}

func TestNormalize_fullBrandBeforeCamelSplit(t *testing.T) {
	// WhatsApp harus jadi fonetik, BUKAN dipecah "Whats App".
	got := Normalize("buka WhatsApp", LevelFull, "id")
	if strings.Contains(got.Text, "Whats App") {
		t.Fatalf("brand split by camelCase — loanwords must run first: %q", got.Text)
	}
}

func TestNormalize_appliedStepsRecorded(t *testing.T) {
	got := Normalize("halo", LevelFull, "id")
	if len(got.AppliedSteps) == 0 {
		t.Fatal("applied steps should be recorded")
	}
	joined := strings.Join(got.AppliedSteps, ",")
	for _, step := range []string{"markup", "unicode", "loanwords-id", "punct", "expand-id"} {
		if !strings.Contains(joined, step) {
			t.Errorf("missing step %q in %v", step, got.AppliedSteps)
		}
	}
}

func TestNormalize_englishAmpersand(t *testing.T) {
	got := Normalize("A & B", LevelFull, "en")
	if !strings.Contains(got.Text, "and") {
		t.Fatalf("english ampersand should be 'and': %q", got.Text)
	}
}
