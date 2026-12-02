package httpapi

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// #1291: a run on an example is not saved, so the answer must carry the
// scenarios just run, not the example's stored ones read back for the view.
func TestUnsavedExampleRunAnswersWithItsOwnScenarios(t *testing.T) {
	e := newPrivacyReadEnv(t)
	c := e.newCase(t, "case_examplerun", "")
	c.Pinned = true
	c.Scenarios = []store.Scenario{{Label: "Stored setup", Facts: "stored"}}
	if err := e.cs.Put(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	run := c
	run.Scenarios = []store.Scenario{{Label: "My setup", Facts: "mine"}}
	r := httptest.NewRequest("POST", "/v1/cases/"+c.ID+"/scenarios", nil)
	r.SetPathValue("id", c.ID)
	label := func(f map[string]any) string {
		ss, _ := f["scenarios"].([]map[string]any)
		if len(ss) != 1 {
			t.Fatalf("scenarios %v", f["scenarios"])
		}
		l, _ := ss[0]["label"].(string)
		return l
	}
	if got := label(e.a.unsavedScenarioFields(r, run)); got != "My setup" {
		t.Fatalf("answered with %q, want the run's own scenario", got)
	}
}
