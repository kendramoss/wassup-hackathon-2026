package httpapi

import (
	"context"
	"testing"
)

// Live on undelabs.dev: a signed-in user's GET /v1/cases answered 422
// privacy_blocked, so the Examples page hung. One row that cannot be shown
// safely must not hide the others.
func TestCaseListSurvivesARowWithoutAPrivacyView(t *testing.T) {
	hs, _, mem := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
	})
	code, out := hs.doAs(t, "POST", "/v1/cases/predict", heatGunBody(t), user("zoe"))
	if code != 201 {
		t.Fatalf("predict: %d %v", code, out)
	}
	id, _ := out["id"].(string)
	saved, err := mem.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	legacy := saved
	legacy.ID = "case_legacy00001"
	legacy.PrivacySourceVersion = 0
	legacy.PrivacyBasis = ""
	if err := mem.Put(context.Background(), legacy); err != nil {
		t.Fatal(err)
	}
	code, out = hs.doAs(t, "GET", "/v1/cases", "", user("zoe"))
	if code != 200 {
		t.Fatalf("list: %d %v", code, out)
	}
	rows, _ := out["cases"].([]any)
	seen := false
	for _, raw := range rows {
		if row, _ := raw.(map[string]any); row["id"] == id {
			seen = true
		}
	}
	if !seen {
		t.Errorf("the user's own case is missing: %v", out)
	}
}
