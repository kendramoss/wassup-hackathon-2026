package confidential

import (
	"context"
	"strings"
	"testing"
)

func TestY1CountryMaterialDescriptorsKeepOriginFacts(t *testing.T) {
	for name, text := range map[string]string{
		"csv cells":    "item,origin\nVietnam Cotton,Vietnam\nThailand Wool,Thailand",
		"list":         "Vietnam Cotton Fabric, Thailand Steel Bracket",
		"origin label": "Origin: Vietnam Cotton Fabric\nMade in China Steel Bracket",
		"made in":      "Made in Vietnam Cotton Fabric and Thailand Wool Yarn.",
	} {
		t.Run(name, func(t *testing.T) {
			res, err := NewDetector(NewNER()).Detect(context.Background(), text, nil)
			if err != nil {
				t.Fatalf("a descriptor list must not be refused: %v", err)
			}
			for _, s := range res.Spans {
				t.Errorf("origin or material fact redacted as %s: %q", s.Class, text[s.Start:s.End])
			}
		})
	}
}

func TestY1PersonCuesStillRedactCountryAndMaterialNames(t *testing.T) {
	for name, c := range map[string]struct{ text, gone string }{
		"i am":      {"Hello, I am Jordan Steel and I ship goods.", "Jordan Steel"},
		"ask":       {"Please ask Chad Wood to confirm the origin.", "Chad Wood"},
		"attn":      {"Attn: Thailand Wool regarding the order.", "Thailand Wool"},
		"signed by": {"signed by Jordan Cotton on file", "Jordan Cotton"},
	} {
		t.Run(name, func(t *testing.T) {
			out := redactWith(t, c.text, nil)
			if strings.Contains(out, c.gone) {
				t.Fatalf("person next to a cue survived: %s", out)
			}
		})
	}
}

func TestY1InventoryAndRoleColumnsBeatDescriptorShape(t *testing.T) {
	inv := NewInventory()
	inv.Add(ClassCompany, "Vietnam Cotton")
	out := redactWith(t, "Vietnam Cotton Fabric, Thailand Steel Bracket", inv)
	if strings.Contains(out, "Vietnam Cotton") || !strings.Contains(out, "Thailand Steel Bracket") {
		t.Fatalf("a known company that looks like a product must still go, its neighbours stay: %s", out)
	}
	out = redactWith(t, "supplier,contact,qty\nBolts Ltd,Jordan Steel,4\n", nil)
	if strings.Contains(out, "Jordan Steel") {
		t.Fatalf("a contact column is a person even if the name looks like a material: %s", out)
	}
}

func TestY1CountryMaterialPersonsInProseOrAfterCuesAreRedacted(t *testing.T) {
	for name, c := range map[string]struct{ text, gone string }{
		"sentence subject": {"Jordan Steel will call tomorrow about the shipment.", "Jordan Steel"},
		"sentence object":  {"We spoke with Jordan Steel yesterday.", "Jordan Steel"},
		"cue on own line":  {"Attn: Thailand Wool\nRe: the order", "Thailand Wool"},
		"cue in a list":    {"Contact: Jordan Cotton, Vietnam", "Jordan Cotton"},
	} {
		t.Run(name, func(t *testing.T) {
			out := redactWith(t, c.text, nil)
			if strings.Contains(out, c.gone) {
				t.Fatalf("a person survived: %s", out)
			}
		})
	}
}

func TestX1ProsePreservedFactsAreAssertedIndependently(t *testing.T) {
	for _, c := range []struct{ text, partial, tail string }{
		{"Hello, I am Tarquin Oddleigh and I ship goods.", "Tarquin", "and I ship goods."},
		{"Please ask Marlowe Quibbleton to confirm the origin.", "Quibbleton", "to confirm the origin."},
	} {
		inv := NewInventory()
		inv.Add(ClassPerson, c.partial)
		out := redactWith(t, c.text, inv)
		if !strings.Contains(out, c.tail) {
			t.Errorf("prose %q was damaged: %s", c.tail, out)
		}
	}
}
