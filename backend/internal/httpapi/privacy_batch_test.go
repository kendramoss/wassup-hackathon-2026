package httpapi

import "testing"

// With privacy on, the batch envelope (summary, totals) has no case of its
// own. It must not be read as a case named "batch" from the path, which
// answered 404 "not found" after every product was already checked.
func TestPrivacyBatchAnswersItsRows(t *testing.T) {
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) { enableWorkflowPrivacy(t, d) })
	body := `{"items":[{"name":"Drill","facts":"Cordless drill. Motor made in China, assembled in Thailand."},{"name":"Gaiter","facts":"Knit gaiter. Fabric knit in China, cut and sewn in Vietnam."}]}`
	code, out := hs.do(t, "POST", "/v1/cases/batch", body)
	if code != 200 {
		t.Fatalf("batch %d %v", code, out)
	}
	rows, _ := out["rows"].([]any)
	if len(rows) != 2 {
		t.Fatalf("want 2 rows, got %d: %v", len(rows), out)
	}
	if _, ok := out["summary"].(map[string]any); !ok {
		t.Fatalf("no summary: %v", out)
	}
}
