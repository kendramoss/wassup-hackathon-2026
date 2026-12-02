package httpapi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// Live on undelabs.dev (#1157): the Gas grill and Paper napkins examples
// answered 422 privacy_blocked to everyone. Their Indonesian plant has the ID
// "id"; as a private token it also replaced every "id" field name, and the
// case view refused the whole case.
func TestCaseWithACountryCodePlantIDOpens(t *testing.T) {
	for _, demoID := range []string{"gas-grill-2023", "paper-napkins-2024"} {
		t.Run(demoID, func(t *testing.T) {
			hs, _, mem := teamsHarness(t, func(d *Deps) {
				d.StrictAuth, d.CaseOwnership = true, true
				enableWorkflowPrivacy(t, d)
			})
			demo := findDemoByID(mustDemos(t), demoID)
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
			c := store.Case{ID: "case_countryplant1", Date: in.Date, Facts: in.Facts, Product: in.Product, Pinned: true,
				DisplayName: demo.Title, CreatedAt: time.Now(), UpdatedAt: time.Now(),
				Prediction: domain.Prediction{Confidence: 0.9, CitedRulings: []string{"N341898"}}}
			if err := mem.Put(context.Background(), c); err != nil {
				t.Fatal(err)
			}
			for _, who := range []map[string]string{user("zoe"), nil} {
				if code, out := hs.doAs(t, "GET", "/v1/cases/"+c.ID, "", who); code != 200 {
					t.Fatalf("view %d %v", code, out)
				}
			}
		})
	}
}
