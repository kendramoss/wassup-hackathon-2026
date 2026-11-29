package confidential

import (
	"context"
	"strings"
	"testing"
)

func devfixDetect(t *testing.T, text string) []Span {
	t.Helper()
	d, err := NewDetector(NewNER()).Detect(context.Background(), text, nil)
	if err != nil {
		t.Fatal(err)
	}
	return d.Spans
}

func devfixCovers(text string, spans []Span, part string) bool {
	for _, s := range spans {
		if strings.Contains(text[s.Start:s.End], part) {
			return true
		}
	}
	return false
}

// A person beside a raw identifier must be detected on the first pass, exactly
// as it is once that identifier has already been projected.
func TestDevfixPersonBesideRawIdentifierIsDetectedOnFirstPass(t *testing.T) {
	people := []struct{ name, part string }{
		{"Brisk Vandermolen-Quist", "Quist"},
		{"Ansgar Quillthorpe-Venn", "Venn"},
		{"Wilhelmina Strand-Ekhart", "Ekhart"},
		{"Élodie Marchetti-Vaux", "Vaux"},
		{"Bastien Okonkwo-Feld", "Feld"},
	}
	neighbours := []string{
		"<!-- note: approver=tavian.rellick@harnwick.example.org %s -->",
		"<!-- hidden: owner=+65 6123 4567 %s -->",
	}
	for _, p := range people {
		for _, n := range neighbours {
			text := "Visible: Steel brackets in Mexico.\n" + strings.Replace(n, "%s", p.name, 1) + "\nEnd."
			spans := devfixDetect(t, text)
			if !devfixCovers(text, spans, p.part) {
				t.Errorf("person %q beside raw identifier was missed: %v", p.name, spans)
			}
		}
	}
}

// Detection must not depend on whether the neighbouring identifier was already
// replaced by a placeholder.
func TestDevfixVerdictIsStableAcrossProjection(t *testing.T) {
	raw := "Visible: Steel in Mexico.\n<!-- note: approver=tavian.rellick@harnwick.example.org Brisk Vandermolen-Quist -->\nEnd."
	done := strings.Replace(raw, "tavian.rellick@harnwick.example.org", "[EMAIL_aaaaaaaaaaaaaaaaaaaaaaaaaa]", 1)
	if !devfixCovers(raw, devfixDetect(t, raw), "Quist") || !devfixCovers(done, devfixDetect(t, done), "Quist") {
		t.Fatal("person verdict depends on the neighbouring identifier's projection state")
	}
}

func TestDevfixSpansStayInsideTheOriginalSource(t *testing.T) {
	text := "Ré: Steel in Mexico.\n<!-- note: approver=tavian.rellick@harnwick.example.org Élodie Marchetti-Vaux -->\nPlant 8708.70.4530."
	spans := devfixDetect(t, text)
	out, err := Apply(text, spans, func(Class, string) (string, error) { return "<x>", nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"Marchetti", "Vaux", "tavian"} {
		if strings.Contains(out, gone) {
			t.Fatalf("%q survived: %q", gone, out)
		}
	}
	for _, keep := range []string{"Mexico", "8708.70.4530", "Steel", "Plant"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("lost %q: %q", keep, out)
		}
	}
}

// The masked view must not invent people out of legal, material and value text
// that sits beside an identifier.
func TestDevfixLegalAndMaterialControlsStayVisible(t *testing.T) {
	controls := []string{
		"Sent to tavian.rellick@harnwick.example.org. Cotton fabric woven in Thailand under 5208.12.40.",
		"approver=tavian.rellick@harnwick.example.org Portland Cement, Mexico, USD 12,300 per 1,000 units, 19 C.F.R. 102.21.",
		"owner=+65 6123 4567 Kevlar fibre from Malaysia, HTSUS 2026 Revision 23, 4.5% duty.",
		"<!-- hidden: reviewer=a.b@c.example.com Customs and Border Protection ruling N351809 -->",
	}
	for _, text := range controls {
		for _, s := range devfixDetect(t, text) {
			switch s.Class {
			case ClassEmail, ClassPhone:
			default:
				t.Errorf("legal/material text %q treated as %s in %q", text[s.Start:s.End], s.Class, text)
			}
		}
	}
}

func TestDevfixMaskPreservesOffsetsAndIsIdempotentWithoutFindings(t *testing.T) {
	text := "Mexico é 8708.70.4530 end"
	view, changed := maskIdentifiers(text, nil)
	if changed || view != text {
		t.Fatal("masking with no findings must be a no-op")
	}
	s := strings.Index(text, "8708")
	view, changed = maskIdentifiers(text, []nspan{{s: s, e: s + len("8708.70.4530")}})
	if !changed || len(view) != len(text) || view[:s] != text[:s] || !strings.HasSuffix(view, " end") {
		t.Fatalf("mask moved offsets or touched neighbours: %q", view)
	}
	if view[s] != '[' || view[s+len("8708.70.4530")-1] != ']' {
		t.Fatalf("placeholder shape: %q", view)
	}
}
