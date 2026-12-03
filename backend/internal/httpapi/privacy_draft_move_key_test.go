package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Live on undelabs.dev (#1342): with privacy on, the Draft step sent the move
// key of the case's first shown plan, built from the case as a read returns
// it, and the export answered move_key:not_found. Every plan a read shows
// must draft by the key the browser builds from it.
func TestDraftByTheKeyAReadShowsWithPrivacy(t *testing.T) {
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
	})
	_, c := hs.doAs(t, "POST", "/v1/cases/predict", heatGunBody(t), user("zoe"))
	id, _ := c["id"].(string)
	if code, out := hs.doAs(t, "POST", "/v1/cases/"+id+"/plan", `{"target":"Thailand"}`, user("zoe")); code != http.StatusOK {
		t.Fatalf("plan %d %v", code, out)
	}
	code, read := hs.doAs(t, "GET", "/v1/cases/"+id, "", user("zoe"))
	if code != http.StatusOK {
		t.Fatalf("read %d", code)
	}
	plan, _ := read["plan"].(map[string]any)
	var keys []string
	for _, list := range []string{"plans", "rejected"} {
		ps, _ := plan[list].([]any)
		for _, p := range ps {
			pm, _ := p.(map[string]any)
			mv, _ := pm["move"].([]any)
			var parts []string
			for _, m := range mv {
				mm, _ := m.(map[string]any)
				parts = append(parts, mm["group"].(string)+"@"+mm["to_plant"].(string))
			}
			if len(parts) > 0 && (list == "plans" || pm["rejection_kind"] == "below_confidence") {
				keys = append(keys, strings.Join(parts, "+"))
			}
		}
	}
	if len(keys) == 0 {
		t.Fatalf("no plans to draft: %v", plan)
	}
	// The Draft step asks for a plan of the latest search by its place (#1342).
	shown, _ := plan["plans"].([]any)
	for i := range shown {
		body, _ := json.Marshal(map[string]any{"plan_index": i, "preview": true})
		if code, out := hs.doAs(t, "POST", "/v1/cases/"+id+"/export", string(body), user("zoe")); code != http.StatusOK {
			t.Errorf("draft plan %d = %d %v", i, code, out["message"])
		}
	}
	for _, k := range keys {
		body, _ := json.Marshal(map[string]any{"move_key": k, "preview": true})
		if code, out := hs.doAs(t, "POST", "/v1/cases/"+id+"/export", string(body), user("zoe")); code != http.StatusOK {
			t.Errorf("draft %q = %d %v", k, code, out["message"])
		}
	}
}
