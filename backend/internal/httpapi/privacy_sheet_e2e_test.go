package httpapi

import (
	"bytes"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// #1180, through the privacy workflow as production runs it: the heat gun
// sample CSV keeps all six of its groups and both plants' capabilities, and
// no model reads the parts. Before, the workflow dropped the table rows on
// the way to the handler, so the code parser never ran.
func TestSourceSheetKeepsItsGroupsThroughPrivacy(t *testing.T) {
	csv, err := os.ReadFile("../../../frontend/public/samples/heatgun-bom.csv")
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	keys := apikey.New(apikey.NewMemory())
	var raw *llm.Fake
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		d.Logger = slog.New(slog.NewTextHandler(&logs, nil))
		raw = llm.FakeText(preserveAnswer)
		guarded := d.Privacy.GuardModel(raw, "preserve")
		d.MediaExtractor = extract.New(guarded, "m")
		d.Extractor = extract.New(guarded, "m")
		d.Engine = &importCapture{m: guarded, base: &fakeEngine{conf: .97}}
	})
	defer func() {
		if t.Failed() {
			for _, l := range strings.Split(logs.String(), "\n") {
				if strings.Contains(l, "sheet read by AI") {
					t.Log(l)
				}
			}
		}
	}()
	var seen [][]string
	sheetRowsHook = func(rows [][]string) { seen = rows }
	defer func() { sheetRowsHook = nil }()
	defer func() {
		if t.Failed() {
			for _, r := range seen {
				t.Logf("row %q", r)
			}
		}
	}()
	key := issueSourceKey(t, keys, "owner")
	before := len(raw.Calls())
	draft := draftOf(t, hs, key, []upload{{"heatgun-bom.csv", "text/csv", csv}}, map[string]string{"family": "motorised_tools_small_appliances"})
	if n := len(raw.Calls()) - before; n != 0 {
		t.Errorf("%d model calls read a sheet that states its groups", n)
	}
	comps, _ := sub(t, draft, "product", "components").([]any)
	if len(comps) != 13 {
		t.Fatalf("%d parts, want 13", len(comps))
	}
	groups := map[string]bool{}
	for _, c := range comps {
		g, _ := c.(map[string]any)["group"].(string)
		groups[g] = true
	}
	for _, g := range []string{"motor_fan_assembly", "switch_cord_minor_parts", "pcba", "housing_moulding", "heating_element", "cord_knobs_covers"} {
		if !groups[g] {
			t.Errorf("group %s lost; got %v", g, groups)
		}
	}
	plants, _ := sub(t, draft, "product", "plants").([]any)
	for _, p := range plants {
		if caps, _ := p.(map[string]any)["capabilities"].([]any); len(caps) < 6 {
			t.Errorf("plant keeps only %v", caps)
		}
	}
	if got := sub(t, draft, "source"); got != "sheet" {
		t.Errorf("source %v, want sheet", got)
	}
	if got := sub(t, draft, "product", "hts"); got != "8419.89.95" {
		t.Errorf("product hts %v, want the file's 8419.89.95", got)
	}
}
