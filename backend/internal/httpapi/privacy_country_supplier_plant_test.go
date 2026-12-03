package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
)

// #1332: demo file 06 as it was before #1331. Its bought-in plant is named
// "China suppliers"; checked with no product type, the facts written from the
// file name that plant and the check answered 422 privacy_blocked.
const countrySupplierPlantCSV = `Name,Country,Plant,Group,Type,Plant capabilities,Qty,Unit cost (USD),Annual units,Unit price (USD),HTS code
"LED printed circuit board assembly (PCBA), populated with a South Korean LED",China,China suppliers,led_pcba,component,led_pcba; lens; base_harness_seals,1,1.60,150000,14.00,9405.11.40
lens,China,China suppliers,lens,component,,1,0.55,,,
lamp base,China,China suppliers,base_harness_seals,component,,1,0.70,,,
wiring harness,China,China suppliers,base_harness_seals,component,,1,0.45,,,
PVC sealing and O-ring,China,China suppliers,base_harness_seals,component,,1,0.12,,,
assemble the lens with the O-ring,Thailand,Bangsaotong plant,final_assembly,operation,led_pcba; lens; base_harness_seals; final_assembly,,0.90,,,
assemble the PCBA to the lamp base,Thailand,Bangsaotong plant,final_assembly,operation,,,,,,
assemble the harness (connect the wires with the plug and the light head),Thailand,Bangsaotong plant,final_assembly,operation,,,,,,
seal and test,Thailand,Bangsaotong plant,final_assembly,operation,,,,,,
Bac Ninh plant,Vietnam,Bac Ninh plant,,plant,led_pcba; lens; base_harness_seals; final_assembly,,,,,
`

func TestCountrySupplierPlantChecksWithNoProductType(t *testing.T) {
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(llm.FakeText(emptyTextAnswer), "source-files")
		d.MediaExtractor = extract.New(guarded, "m")
		d.Extractor = extract.New(guarded, "m")
		idx := retrieval.NewBM25([]domain.Ruling{{ID: "N350002", Facts: "An LED lamp is assembled in Thailand.\n", Holding: "Thailand."}}, engine.PrecedentText)
		model := d.Privacy.GuardModel(&llm.Fake{Respond: func(r llm.Request) (llm.Response, error) {
			return llm.Response{Text: `{"origin_country":"China","essential_character":"x","decisive_step":"y","flip":null,"confidence":0.97,"reasoning":"z"}`}, nil
		}}, "engine")
		d.Engine = engine.New(model, idx, engine.Options{Model: "gemini-4-argon", K: 1, MaxOutputTokens: 8000})
	})
	body, ct := mediaBody(t, []upload{{"06-led-tub-light.csv", "text/csv", []byte(countrySupplierPlantCSV)}}, nil)
	req := httptest.NewRequest("POST", "/v1/sources", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	for k, v := range user("zoe") {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	var up map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &up)
	if rec.Code != 201 {
		t.Fatalf("upload %d %s", rec.Code, rec.Body.String())
	}
	c, draft := hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, user("zoe"))
	if c != 200 {
		t.Fatalf("read %d %v", c, draft)
	}
	delete(draft, "family")
	if p, _ := draft["product"].(map[string]any); p != nil && (p["name"] == nil || p["name"] == "") {
		p["name"] = "LED tub light"
	}
	// The page writes the facts itself when no product type is picked
	// (frontend structuredFacts, extract.StructuredFacts): every part line
	// names its plant, "made in China at China suppliers, China".
	var product domain.Product
	if err := json.Unmarshal([]byte(stringMustJSON(draft["product"])), &product); err != nil {
		t.Fatal(err)
	}
	facts := extract.StructuredFacts(product)
	if !strings.Contains(facts, "at China suppliers, China") {
		t.Fatalf("facts do not name the plant: %q", facts)
	}
	pb := demoPredictBody(draft)
	pb["facts"] = facts
	if pc, out := hs.doAs(t, "POST", "/v1/cases/predict", stringMustJSON(pb), user("zoe")); pc != 201 {
		t.Fatalf("check %d %v", pc, out)
	}
}
