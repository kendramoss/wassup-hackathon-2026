package httpapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func TestDemoPartsSheetsTakeTheFamilyTheirGroupsName(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	family := &fakeFamily{}
	raw := llm.FakeText(preserveAnswer)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(raw, "demo-sheets")
		d.MediaExtractor = extract.New(guarded, "test")
		d.Extractor = extract.New(guarded, "test")
		d.Family = family
	})
	key := issueSourceKey(t, keys, "owner")
	files, err := filepath.Glob("../../../docs/demo-files/*.csv")
	if err != nil || len(files) != 10 {
		t.Fatalf("demo files %d %v", len(files), err)
	}
	want := map[string]string{"06-led-tub-light-n350085.csv": "led_lights", "08-paper-napkins-n341898.csv": "paper_tissue_products"}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(f)
		got := draftOf(t, hs, key, []upload{{name, "text/csv", b}}, nil)
		if got["source"] != "sheet" {
			t.Errorf("%s: source %v", name, got["source"])
		}
		t.Logf("%s: family %v (%v)", name, got["family"], got["family_source"])
		if w, ok := want[name]; ok {
			if got["family"] != w || got["family_source"] != "ai" {
				t.Errorf("%s: family %v (%v), want %s", name, got["family"], got["family_source"], w)
			}
			for _, c := range sub(t, got, "product", "components").([]any) {
				if g, _ := c.(map[string]any)["group"].(string); g == "" || strings.Contains(g, "[") {
					t.Errorf("%s: part group %q", name, g)
				}
			}
		}
	}
	if family.got != "" || len(raw.Calls()) != 0 {
		t.Fatal("a structured sheet called a model")
	}
}
