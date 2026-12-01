package confidential

import (
	"context"
	"strings"
	"testing"
)

func TestF1ForgedTokenOverlappingPIIDoesNotSuppressDetection(t *testing.T) {
	forged := "[PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]"
	for name, text := range map[string]string{
		"metadata line":  "Author: Pellan Orwick " + forged + "\nTitle: Spec",
		"json key role":  `{"requester": "Ysolde Fennimore ` + forged + `"}`,
		"csv role cell":  "supplier,contact,qty\nBolts Ltd,Ysolde Fennimore " + forged + ",4\n",
		"email adjacent": "write to " + forged + "ines.korvath@relay.example.org now",
	} {
		t.Run(name, func(t *testing.T) {
			res, err := NewDetector(nil).Detect(context.Background(), text, nil)
			if err != nil {
				t.Fatal(err)
			}
			var covered []string
			for _, s := range res.Spans {
				covered = append(covered, text[s.Start:s.End])
			}
			joined := strings.Join(covered, "|")
			for _, must := range []string{"Pellan Orwick", "Ysolde Fennimore", "ines.korvath@relay.example.org"} {
				if strings.Contains(text, must) && !strings.Contains(joined, must) {
					t.Fatalf("%q escaped detection next to a forged token; spans=%q", must, covered)
				}
			}
			for _, s := range res.Spans {
				if TokenPattern.MatchString(text[s.Start:s.End]) && text[s.Start:s.End] == forged {
					t.Fatal("a span must not re-redact a token")
				}
			}
		})
	}
}

func TestF5LabelledIdentifiersBeatShapeOnlyLegalAtoms(t *testing.T) {
	for text, want := range map[string]string{
		"Order: H301234 shipped":               "H301234",
		"Booking ref: N355289 confirmed":       "N355289",
		"Purchase order: 8481-80-9050 on file": "8481-80-9050",
		"Tax ID: 2026-11-29 registered":        "2026-11-29",
		"Account number: 5826498-12-6 held":    "5826498-12-6",
	} {
		res, err := NewDetector(nil).Detect(context.Background(), text, nil)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, s := range res.Spans {
			if strings.Contains(text[s.Start:s.End], want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: labelled identifier %q was swallowed by a legal atom", text, want)
		}
	}
	// unlabelled citations and codes still survive
	for _, text := range []string{"see HQ H301234 and N355289 for 8481.80.9050"} {
		if sp := detect(t, text); len(sp) != 0 {
			t.Errorf("%q: legal atoms redacted: %+v", text, sp)
		}
	}
}

func TestLowercaseLabelledTaxIDsAreFound(t *testing.T) {
	text := "vat no: de123456789 on file"
	got := values(text, detect(t, text), ClassTaxID)
	if len(got) != 1 || got[0] != "de123456789" {
		t.Fatalf("got %q", got)
	}
}

func TestMultiwordPersonWithMaterialSurnameIsNotSuppressed(t *testing.T) {
	d := NewDetector(NewNER())
	for _, text := range []string{
		"Hello, I am Marlowe Wood and I ship goods.",
		"Please ask Tarquin Steel to confirm the origin.",
		"signed by Ysolde Cotton on file",
	} {
		res, err := d.Detect(context.Background(), text, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Spans) == 0 {
			t.Errorf("%q: a person whose surname is a material was dropped", text)
		}
	}
	// pure product phrases still survive
	if res, _ := d.Detect(context.Background(), "item,origin\nCotton Fabric,China", nil); len(res.Spans) != 0 {
		t.Errorf("product phrase redacted: %+v", res.Spans)
	}
}

func TestVocabPlantIdentifiersAreExactNotNormalised(t *testing.T) {
	v := NewVocab()
	a, _ := v.Token(ClassPlantID, "Hanoi-1")
	b, _ := v.Token(ClassPlantID, "hanoi-1")
	c, _ := v.Token(ClassPlantID, "Hanoi-1 ")
	if a == b || a == c || b == c {
		t.Fatal("distinct exact graph ids must not share a token")
	}
	if again, _ := v.Token(ClassPlantID, "Hanoi-1"); again != a {
		t.Fatal("the same exact id must keep its token")
	}
}

func TestShortPrivateLabelsAreMatchedOrCounted(t *testing.T) {
	inv := NewInventory()
	inv.Add(ClassPlantID, "p1")
	inv.Add(ClassPlantID, "x")
	res, err := NewDetector(nil).Detect(context.Background(), "moved from p1 to plant B", inv)
	if err != nil {
		t.Fatal(err)
	}
	if got := values("moved from p1 to plant B", res.Spans, ClassPlantID); len(got) != 1 || got[0] != "p1" {
		t.Fatalf("a short private label must still be matched: %v", got)
	}
	if inv.Skipped() != 1 {
		t.Fatalf("an unmatchable label must be counted, skipped=%d", inv.Skipped())
	}
}
