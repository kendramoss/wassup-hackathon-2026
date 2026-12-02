package httpapi

import (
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
	p, _ := got["product"].(map[string]any)
	parts, _ := p["components"].([]any)
	if len(parts) != 5 {
		t.Fatalf("got %d rows, want all 5", len(parts))
	}
	last, _ := parts[4].(map[string]any)
	if last["name"] != "Final assembly" || last["made_in"] != "Thailand" {
		t.Fatalf("last row %v", last)
	}
}
