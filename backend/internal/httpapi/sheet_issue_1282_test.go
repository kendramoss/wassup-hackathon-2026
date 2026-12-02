package httpapi

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// #1282: the five-row parts list from the issue is read by code, with no
// model call, and its last row is the assembly.
func TestIssueCSVReadsWithoutAModel(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	family := &fakeFamily{}
	raw := llm.FakeText(preserveAnswer)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(raw, "issue-1282")
		d.MediaExtractor = extract.New(guarded, "test")
		d.Extractor = extract.New(guarded, "test")
		d.Family = family
	})
	key := issueSourceKey(t, keys, "owner")
	csv := "part,country of origin\nMotor,China\nHeating coil,China\nPlastic housing,Thailand\nPower cord,Malaysia\nFinal assembly,Thailand\n"
	got := draftOf(t, hs, key, []upload{{"parts.csv", "text/csv", []byte(csv)}}, nil)
	if n := len(raw.Calls()); n != 0 || family.got != "" {
		t.Fatalf("model calls %d, family %q", n, family.got)
	}
	if got["source"] != "sheet" {
		t.Fatalf("not read by code: %v", got["source"])
	}
}

// #1282: the issue's last row says where the product is put together, so it
// becomes the final assembly at the Thailand plant, not a fifth part.
func TestIssueCSVAssemblyRowIsTheAssembly(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	raw := llm.FakeText(preserveAnswer)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(raw, "issue-1282")
		d.MediaExtractor = extract.New(guarded, "test")
		d.Extractor = extract.New(guarded, "test")
		d.Family = &fakeFamily{}
	})
	key := issueSourceKey(t, keys, "owner")
	csv := "part,country of origin\nMotor,China\nHeating coil,China\nPlastic housing,Thailand\nPower cord,Malaysia\nFinal assembly,Thailand\n"
	got := draftOf(t, hs, key, []upload{{"parts.csv", "text/csv", []byte(csv)}}, nil)
	p, _ := got["product"].(map[string]any)
	parts, _ := p["components"].([]any)
	ops, _ := p["operations"].([]any)
	if len(parts) != 4 || len(ops) != 1 {
		t.Fatalf("parts %d, operations %d: %v", len(parts), len(ops), p)
	}
	op, _ := ops[0].(map[string]any)
	country := ""
	for _, x := range p["plants"].([]any) {
		if pl, _ := x.(map[string]any); pl["id"] == op["plant"] {
			country, _ = pl["country"].(string)
		}
	}
	if op["name"] != "Final assembly" || country != "Thailand" {
		t.Fatalf("assembly %v in %q", op, country)
	}
	if len(raw.Calls()) != 0 {
		t.Fatalf("%d model calls", len(raw.Calls()))
	}
}

// Only a row that names the assembly itself moves; a subassembly is a part.
func TestAssemblyRowMatchesOnlyTheAssembly(t *testing.T) {
	for name, want := range map[string]bool{
		"Final assembly": true, "Assembly": true, "Assembled in": true, "final assembly and testing": true, "Assembly plant": true,
		"Motor-fan assembly": false, "PCB assembly": false, "Assembly screws": false, "Motor": false,
	} {
		if got := assemblyRow.MatchString(name); got != want {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}
}

// #1262: a sheet with no column that could hold a country is refused at
// once with a fixed reason, never sent to a model.
func TestSheetWithNoCountryColumnIsRefusedAtOnce(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	family := &fakeFamily{}
	raw := llm.FakeText(preserveAnswer)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(raw, "issue-1262")
		d.MediaExtractor = extract.New(guarded, "test")
		d.Extractor = extract.New(guarded, "test")
		d.Family = family
	})
	key := issueSourceKey(t, keys, "owner")
	code, out := extractStatus(t, hs, key, []upload{{"parts.csv", "text/csv", []byte("name,qty\nMotor,1\nFan,2\n")}})
	if code != 400 || out["message"] != "invalid input: country:missing" {
		t.Fatalf("got %d %v", code, out)
	}
	if len(raw.Calls()) != 0 || family.got != "" {
		t.Fatalf("%d model calls, family check %q", len(raw.Calls()), family.got)
	}
}

// extractStatus uploads files and runs the source extract, returning its
// status and body whatever they are.
func extractStatus(t *testing.T, hs harness, key string, files []upload) (int, map[string]any) {
	t.Helper()
	code, up := postSourceFields(t, hs, key, files, nil)
	if code != 201 {
		t.Fatalf("upload %d %v", code, up)
	}
	return hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, map[string]string{"X-API-Key": key})
}

// #1262: a 100-row name,country file is read by code, all 100 parts, with
// no model call, so the page can say how many parts the file has.
func TestHundredRowSheetIsReadByCode(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	family := &fakeFamily{}
	raw := llm.FakeText(preserveAnswer)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(raw, "issue-1262")
		d.MediaExtractor = extract.New(guarded, "test")
		d.Extractor = extract.New(guarded, "test")
		d.Family = family
	})
	key := issueSourceKey(t, keys, "owner")
	var b strings.Builder
	b.WriteString("name,country\n")
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&b, "Part %d,China\n", i)
	}
	got := draftOf(t, hs, key, []upload{{"big.csv", "text/csv", []byte(b.String())}}, nil)
	if n := len(raw.Calls()); n != 0 || family.got != "" {
		t.Fatalf("model calls %d, family %q", n, family.got)
	}
	p, _ := got["product"].(map[string]any)
	if parts, _ := p["components"].([]any); got["source"] != "sheet" || len(parts) != 100 {
		t.Fatalf("source %v, %d parts", got["source"], len(parts))
	}
}
