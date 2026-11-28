package confidential

import (
	"context"
	"strings"
	"testing"
)

func redactWith(t *testing.T, text string, inv *Inventory) string {
	t.Helper()
	res, err := NewDetector(NewNER()).Detect(context.Background(), text, inv)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Apply(text, res.Spans, func(c Class, raw string) (string, error) { return "<" + string(c) + ">", nil })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestX1PartialInventoryWithLongerNERPersonLeaksNothing(t *testing.T) {
	for _, c := range []struct{ text, partial, tail string }{
		{"Hello, I am Tarquin Oddleigh and I ship goods.", "Tarquin", "I ship goods."},
		{"Hello, I am Tarquin Oddleigh and I ship goods.", "Oddleigh", "I ship goods."},
		{"Please ask Marlowe Quibbleton to confirm the origin.", "Quibbleton", "to confirm the origin."},
	} {
		inv := NewInventory()
		inv.Add(ClassPerson, c.partial)
		out := redactWith(t, c.text, inv)
		for _, leak := range []string{"Tarquin", "Oddleigh", "Marlowe", "Quibbleton"} {
			if strings.Contains(out, leak) {
				t.Errorf("inventory %q + longer NER entity leaked %q: %s", c.partial, leak, out)
			}
		}
		if !strings.Contains(out, c.tail) {
			t.Errorf("legal prose was damaged: %s", out)
		}
	}
}

func TestX1CombineKeepsLongerEntityAndDropsContainedOnes(t *testing.T) {
	strong := []atomSpan{{6, 16}}
	longer := nspan{s: 0, e: 16, class: ClassCompany, ner: true}
	inside := nspan{s: 8, e: 14, class: ClassPerson, ner: true}
	declared := nspan{s: 6, e: 16, class: ClassPlantName, strong: true}
	got := combineNER([]nspan{longer, inside, declared}, strong)
	var hasLonger, hasInside bool
	for _, g := range got {
		if g == longer {
			hasLonger = true
		}
		if g == inside {
			hasInside = true
		}
	}
	if !hasLonger || hasInside || len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	m := Merge([]Span{{Start: 0, End: 16, Class: ClassCompany}, {Start: 6, End: 16, Class: ClassPlantName}})
	if len(m) != 1 || m[0].Start != 0 || m[0].End != 16 {
		t.Fatalf("union must cover the remainder: %+v", m)
	}
}

func TestCountryWordFirstNamesAreNotProductPhrases(t *testing.T) {
	d := NewDetector(NewNER())
	for _, text := range []string{"Hello, I am Jordan Steel and I ship goods.", "Please ask Chad Wood to confirm the origin."} {
		res, _ := d.Detect(context.Background(), text, nil)
		if len(res.Spans) == 0 {
			t.Errorf("%q: a person was suppressed as a product phrase", text)
		}
	}
	for _, text := range []string{"The Vietnam-origin fabric was dyed.", "Cotton Fabric, Thailand origin."} {
		if res, _ := d.Detect(context.Background(), text, nil); len(res.Spans) != 0 {
			t.Errorf("%q: legal phrase redacted %+v", text, res.Spans)
		}
	}
}
