package confidential

import (
	"context"
	"strings"
	"testing"
)

func nerSpans(t *testing.T, text string) []string {
	t.Helper()
	d := NewDetector(NewNER())
	res, err := d.Detect(context.Background(), text, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range res.Spans {
		out = append(out, text[s.Start:s.End])
	}
	return out
}

func TestNERFindsPeopleInSentencesAndCells(t *testing.T) {
	for text, want := range map[string]string{
		"Please ask Marlowe Quibbleton to confirm the origin.": "Marlowe Quibbleton",
		"Hello, I am Tarquin Oddleigh and I ship goods.":       "Tarquin Oddleigh",
		"item,contact,qty\nbolts,Ysolde Fennimore,40":          "Ysolde Fennimore",
		`{"cell": "B1", "value": "Brünnhilde Oakhurst"}`:       `Brünnhilde Oakhurst`,
		"signed by TARQUIN ODDLEIGH on file":                   "TARQUIN ODDLEIGH",
	} {
		got := nerSpans(t, text)
		found := false
		for _, g := range got {
			if strings.Contains(g, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: want a span covering %q, got %q", text, want, got)
		}
	}
}

func TestNERLeavesPlacesLegalMaterialAndProductPhrasesAlone(t *testing.T) {
	for _, text := range []string{
		"The cotton fabric is woven in Vietnam, then dyed in Mexico.",
		"U.S. Customs and Border Protection classified the Kevlar yarn under 19 C.F.R. 102.21.",
		"Parts made in Hong Kong and assembled in United States.",
		"Steel Bracket Assembly shipped from Thailand.",
		"item,origin\nLithium Battery,China",
		"The Portland cement was imported from Canada.",
		"Harmonized Tariff Schedule of the United States, heading 8507.",
	} {
		if got := nerSpans(t, text); len(got) != 0 {
			t.Errorf("%q: unexpected redaction %q", text, got)
		}
	}
}

func TestNERIsLocalAndCancellable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewDetector(NewNER()).Detect(ctx, "Hello, I am Tarquin Oddleigh.", nil); err == nil {
		t.Fatal("cancelled context must abort NER")
	}
}

func TestCountryOriginPhrasesStayLegal(t *testing.T) {
	for _, text := range []string{"The Vietnam-origin fabric was dyed in Mexico.", "Made of cotton fabric, Thailand origin."} {
		if got := nerSpans(t, text); len(got) != 0 {
			t.Errorf("%q: %q", text, got)
		}
	}
}
