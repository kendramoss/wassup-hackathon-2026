package httpapi

import (
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func TestSimpleUploadedSheetDoesNotCallFamilyOrExtractionModels(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	family := &fakeFamily{}
	raw := llm.FakeText(preserveAnswer)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(raw, "simple-sheet")
		d.MediaExtractor = extract.New(guarded, "test")
		d.Extractor = extract.New(guarded, "test")
		d.Family = family
	})
	key := issueSourceKey(t, keys, "owner")
	got := draftOf(t, hs, key, []upload{{"parts.csv", "text/csv", []byte("Name,Country\nMotor,China\nHousing,Thailand\n")}}, nil)
	if family.got != "" {
		t.Fatal("simple sheet invoked family model before code parsing")
	}
	if len(raw.Calls()) != 0 {
		t.Fatalf("simple sheet made %d model calls", len(raw.Calls()))
	}
	if got["source"] != "sheet" {
		t.Fatalf("not deterministic: %v", got["source"])
	}
}

func TestSimpleSheetNeedsNoInventedGroupsOrProductName(t *testing.T) {
	sf := &extract.SheetFacts{Tables: []extract.TableFact{{Source: extract.TableSheet, Rows: []extract.RowFact{
		{Cells: []string{"Name", "Country"}},
		{Cells: []string{"Motor", "China"}},
		{Cells: []string{"Housing", "Thailand"}},
	}}}}
	d, ok, _ := sheetDraftWhy(sf, "", "", nil)
	if !ok {
		t.Fatal("simple named-country rows unnecessarily fell back to AI")
	}
	if d.Product.Name != "" {
		t.Fatalf("missing product name became %q", d.Product.Name)
	}
	if len(d.Product.Components) != 2 {
		t.Fatalf("got %d parts", len(d.Product.Components))
	}
	for _, c := range d.Product.Components {
		if c.Group != "" {
			t.Fatal("group invented")
		}
	}
}
