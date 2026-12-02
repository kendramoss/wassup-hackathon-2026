package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/blob"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// Live on undelabs.dev (#1214): the plan estimate of the pinned heat gun
// answered 503. The route bound no privacy operation, so the planner's read
// of the privacy-scoped engine cache failed closed.
func TestPinnedPlanEstimateAnswersWithPrivacy(t *testing.T) {
	dir := t.TempDir()
	hs, _, mem := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
		eng := engine.New(llm.FakeText("{}"), nil, engine.Options{Model: "gemini-4-argon"})
		d.Planner = planner.New(d.Templates, engine.NewCache(eng, d.Privacy.ScopedBlobs(blob.Dir{Dir: dir}, "engine")), nil, planner.Options{})
	})
	demo := findDemoByID(mustDemos(t), "heatgun-2022")
	if demo == nil {
		t.Fatal("demo missing")
	}
	var in struct {
		Date          string               `json:"date"`
		Family        string               `json:"family"`
		Product       *domain.Product      `json:"product"`
		CurrentOrigin *planner.KnownOrigin `json:"current_origin"`
	}
	if err := json.Unmarshal(demo.Predict, &in); err != nil {
		t.Fatal(err)
	}
	var plan struct {
		Economics *planner.Economics `json:"economics"`
	}
	if err := json.Unmarshal(demo.Plan, &plan); err != nil {
		t.Fatal(err)
	}
	c := store.Case{ID: "case_pinnedestimate1", Date: in.Date, Family: in.Family, Product: in.Product, CurrentOrigin: in.CurrentOrigin,
		Economics: plan.Economics, Pinned: true, DisplayName: demo.Title, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		Prediction: domain.Prediction{Origin: "China", Confidence: 0.9, CitedRulings: []string{"N341898"}}}
	if err := mem.Put(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	for _, who := range []map[string]string{nil, user("zoe")} {
		code, out := hs.doAs(t, "POST", "/v1/cases/"+c.ID+"/plan/estimate", `{"target":"Thailand"}`, who)
		if code != http.StatusOK {
			t.Fatalf("estimate as %v = %d %v", who, code, out)
		}
		if e, _ := out["estimate"].(map[string]any); e == nil || e["moves"].(float64) < 1 {
			t.Fatalf("estimate = %v", out)
		}
	}
}
