package httpapi

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// Live on undelabs.dev (#1165, #1166): the LED tub light example answered 422
// on Draft and showed a raw [PERSON_...] token in the Origin key factor.
func TestTubLightExampleDraftAndOriginRender(t *testing.T) {
	hs, _, mem := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
	})
	demo := findDemoByID(mustDemos(t), "tublight-2025")
	if demo == nil {
		t.Fatal("demo missing")
	}
	var in struct {
		Date    string          `json:"date"`
		Facts   string          `json:"facts"`
		Product *domain.Product `json:"product"`
	}
	if err := json.Unmarshal(demo.Predict, &in); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../eval/results/plan-tublight-2025-near-miss-v1-litellm.json")
	if err != nil {
		t.Fatal(err)
	}
	var plan planner.Result
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	c := store.Case{ID: "case_tublighttest1", Date: in.Date, Facts: in.Facts, Product: in.Product, Pinned: true,
		DisplayName: demo.Title, CreatedAt: time.Now(), UpdatedAt: time.Now(), Plan: &plan,
		Prediction: domain.Prediction{Origin: "China", Confidence: 0.9, CitedRulings: []string{"N350085"},
			KeyFactors: []string{"LED Printed Circuit Board Assembly (PCBA) and Chinese-origin housing components"}}}
	if err := mem.Put(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	for _, who := range []map[string]string{user("zoe"), nil} {
		code, out := hs.doAs(t, "POST", "/v1/cases/"+c.ID+"/export", `{"move_key":"led_pcba@th","preview":true}`, who)
		if code != 200 {
			t.Fatalf("draft %d %v", code, out)
		}
		code, out = hs.doAs(t, "GET", "/v1/cases/"+c.ID, "", who)
		if code != 200 {
			t.Fatalf("view %d %v", code, out)
		}
		b, _ := json.Marshal(out)
		if rawToken.Match(b) {
			t.Fatalf("raw token in view as %v: %s", who, b)
		}
	}
}

var rawToken = regexp.MustCompile(`\[(PERSON|COMPANY)_[a-z0-9]{20,}\]`)
