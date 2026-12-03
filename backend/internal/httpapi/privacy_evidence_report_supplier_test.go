package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
)

// The All checks page: the evidence report of a check whose plant is
// "China suppliers" was refused as
// "Supplier or contact details were found in a table", because its fixed
// sentence "The supplier's bill of materials with values, and the good's FOB
// price" read as a two-cell table row.
func TestEvidenceReportOfSupplierPlantCheck(t *testing.T) {
	for _, csvText := range []string{countrySupplierPlantCSV} {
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
		body, ct := mediaBody(t, []upload{{"06-led-tub-light.csv", "text/csv", []byte(csvText)}}, nil)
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
		pb := demoPredictBody(draft)
		pb["facts"] = facts
		pc, out := hs.doAs(t, "POST", "/v1/cases/predict", stringMustJSON(pb), user("zoe"))
		if pc != 201 {
			t.Fatalf("check %d %v", pc, out)
		}
		for _, path := range []string{"", "/evidence-report"} {
			code, rep := hs.doAs(t, "GET", "/v1/cases/"+out["id"].(string)+path, "", user("zoe"))
			if code != 200 {
				t.Fatalf("GET %q: %d %v", path, code, rep["message"])
			}
		}
	}
}
