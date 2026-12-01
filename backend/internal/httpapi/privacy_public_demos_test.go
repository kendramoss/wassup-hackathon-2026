package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// #1146: the examples page reads /v1/demos with product privacy on, as in prod.
func TestPublicDemosAreServedWithPrivacyOn(t *testing.T) {
	for _, strict := range []bool{false, true} {
		mem := store.NewMemory()
		ds := mustDemos(t)
		hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
			enableWorkflowPrivacy(t, d)
			d.Cases = mem
			d.StrictAuth = strict
		})
		if err := mem.Put(context.Background(), store.Case{
			ID: "case_pinned_demo", Date: "2026-10-16", Pinned: true,
			DisplayName: ds[0].Title, UpdatedAt: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		code, out := hs.do(t, "GET", "/v1/demos", "")
		rows, _ := out["demos"].([]any)
		if code != 200 || len(rows) != len(ds) {
			t.Fatalf("strict=%v list: %d, %d rows, want 200 and %d: %v", strict, code, len(rows), len(ds), out)
		}
		pinned := false
		for _, raw := range rows {
			if row, _ := raw.(map[string]any); row["pinned_case_id"] == "case_pinned_demo" {
				pinned = true
			}
		}
		if !pinned {
			t.Errorf("strict=%v: pinned case id lost", strict)
		}
		code, out = hs.do(t, "GET", "/v1/demos/"+ds[0].ID, "")
		if code != 200 || out["id"] != ds[0].ID {
			t.Errorf("strict=%v get: %d %v", strict, code, out)
		}
	}
}
