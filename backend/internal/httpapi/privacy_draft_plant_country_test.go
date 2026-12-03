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
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
)

// Live on undelabs.dev (#1377): a CSV-uploaded product planned for Vietnam
// drafted "move the LED PCBA (SMT) to ." with no country. With privacy on, the
// stored product holds the plant tokens of the check and the stored plan
// those of the plan search; the export read the stored case as it was, so
// the plan's plant was not one of the product's. The draft must name the
// country, by plan_index and by move_key.
func TestDraftNamesTheCountryOfACSVPlant(t *testing.T) {
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(llm.FakeText(emptyTextAnswer), "source-files")
		d.MediaExtractor = extract.New(guarded, "m")
		d.Extractor = extract.New(guarded, "m")
		idx := retrieval.NewBM25([]domain.Ruling{{ID: "N350002", Facts: "An LED lamp is assembled in Vietnam.\n", Holding: "Vietnam."}}, engine.PrecedentText)
		model := d.Privacy.GuardModel(&llm.Fake{Respond: func(r llm.Request) (llm.Response, error) {
			b, _ := json.Marshal(r.Messages)
			o := "China"
			if strings.Contains(string(b), "Vietnam") {
				o = "Vietnam"
			}
			return llm.Response{Text: `{"origin_country":"` + o + `","essential_character":"x","decisive_step":"y","flip":null,"confidence":0.97,"reasoning":"z"}`}, nil
		}}, "engine")
		d.Engine = engine.New(model, idx, engine.Options{Model: "gemini-4-argon", K: 1, MaxOutputTokens: 8000})
		d.Planner = planner.New(d.Templates, d.Engine, goldenVerifier{}, planner.Options{PlanConfidence: 0.9, Concurrency: 1, MaxMoves: planner.DefaultMaxMoves})
	})
	body, ct := mediaBody(t, []upload{{"desk-lamp-led.csv", "text/csv", []byte(countrySupplierPlantCSV)}}, nil)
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
	code, draft := hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, user("zoe"))
	if code != 200 {
		t.Fatalf("read %d %v", code, draft)
	}
	if p, _ := draft["product"].(map[string]any); p != nil && (p["name"] == nil || p["name"] == "") {
		p["name"] = "LED desk lamp"
	}
	code, c := hs.doAs(t, "POST", "/v1/cases/predict", stringMustJSON(demoPredictBody(draft)), user("zoe"))
	if code != 201 {
		t.Fatalf("check %d %v", code, c)
	}
	id := c["id"].(string)
	if code, out := hs.doAs(t, "POST", "/v1/cases/"+id+"/plan", `{"target":"Vietnam"}`, user("zoe")); code != 200 {
		t.Fatalf("plan %d %v", code, out)
	}
	_, read := hs.doAs(t, "GET", "/v1/cases/"+id, "", user("zoe"))
	plan, _ := read["plan"].(map[string]any)
	shown, _ := plan["plans"].([]any)
	if len(shown) == 0 {
		t.Fatalf("no plans shown: %v", plan)
	}
	var bodies []map[string]any
	for i, p := range shown {
		bodies = append(bodies, map[string]any{"plan_index": i, "preview": true})
		var parts []string
		for _, m := range p.(map[string]any)["move"].([]any) {
			mm := m.(map[string]any)
			parts = append(parts, mm["group"].(string)+"@"+mm["to_plant"].(string))
		}
		bodies = append(bodies, map[string]any{"move_key": strings.Join(parts, "+"), "preview": true})
	}
	for _, b := range bodies {
		code, out := hs.doAs(t, "POST", "/v1/cases/"+id+"/export", stringMustJSON(b), user("zoe"))
		if code != 200 {
			t.Errorf("draft %v = %d %v", b, code, out["message"])
			continue
		}
		text, _ := json.Marshal(out)
		if strings.Contains(string(text), " to .") || !strings.Contains(string(text), "to Vietnam") {
			t.Errorf("draft %v does not name Vietnam: %.400s", b, text)
		}
	}
}
