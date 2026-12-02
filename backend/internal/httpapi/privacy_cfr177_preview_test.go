package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

// Live on undelabs.dev (#1215): with privacy on, the 19 CFR 177 letter
// preview answered 422. Its own interested-parties lines ("- Importer of
// record: [FILL IN: name, address ...]") read as a pasted party table.
func TestCFR177PreviewWithPrivacy(t *testing.T) {
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		d.ExportCFR177 = true
		enableWorkflowPrivacy(t, d)
	})
	_, c := hs.doAs(t, "POST", "/v1/cases/predict", heatGunBody(t), user("zoe"))
	id, _ := c["id"].(string)
	if code, out := hs.doAs(t, "POST", "/v1/cases/"+id+"/plan", `{"target":"Thailand"}`, user("zoe")); code != http.StatusOK {
		t.Fatalf("plan %d %v", code, out)
	}
	if code, out := hs.doAs(t, "PUT", "/v1/cases/"+id+"/pin", `{"pinned":true}`, admin); code != http.StatusOK {
		t.Fatalf("pin %d %v", code, out)
	}
	for _, who := range []map[string]string{user("zoe"), nil} {
		for _, body := range []string{`{"format":"cfr177","preview":true}`, `{"plan_index":0,"format":"cfr177","preview":true}`} {
			code, out := hs.doAs(t, "POST", "/v1/cases/"+id+"/export", body, who)
			md, _ := out["content"].(string)
			if code != http.StatusOK || !strings.Contains(md, "## 1. Interested parties") || !strings.Contains(md, "Importer of record") {
				t.Fatalf("%s as %v = %d %v", body, who, code, out["message"])
			}
		}
	}
}
