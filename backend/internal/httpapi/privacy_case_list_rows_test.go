package httpapi

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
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

type headerGap struct {
	*store.Memory
	missing string
}

func (h headerGap) PrivacyHeader(ctx context.Context, id string) (store.PrivacyHeader, error) {
	if id == h.missing {
		return store.PrivacyHeader{}, store.ErrNotFound
	}
	return h.Memory.PrivacyHeader(ctx, id)
}

// Live on undelabs.dev after #1153: GET /v1/cases answered 404 "store: case
// not found" because one listed case had no privacy header.
func TestCaseListSurvivesARowWithoutAPrivacyHeader(t *testing.T) {
	gap := &headerGap{}
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		gap.Memory = d.Cases.(*store.Memory)
		d.Cases = gap
		enableWorkflowPrivacy(t, d)
	})
	ids := []string{}
	for i := 0; i < 2; i++ {
		code, out := hs.doAs(t, "POST", "/v1/cases/predict", heatGunBody(t), user("zoe"))
		if code != 201 {
			t.Fatalf("predict: %d %v", code, out)
		}
		ids = append(ids, out["id"].(string))
	}
	gap.missing = ids[0]
	code, out := hs.doAs(t, "GET", "/v1/cases", "", user("zoe"))
	if code != 200 {
		t.Fatalf("list: %d %v", code, out)
	}
	seen := false
	for _, raw := range out["cases"].([]any) {
		if row, _ := raw.(map[string]any); row["id"] == ids[1] {
			seen = true
		}
	}
	if !seen {
		t.Errorf("the readable case is missing: %v", out)
	}
}

// The list builds its row views in parallel; the order must not change.
func TestCaseListKeepsItsOrderWithParallelViews(t *testing.T) {
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
	})
	for i := 0; i < 2*listViewWorkers+3; i++ {
		if code, out := hs.doAs(t, "POST", "/v1/cases/predict", heatGunBody(t), user("zoe")); code != 201 {
			t.Fatalf("predict: %d %v", code, out)
		}
	}
	code, out := hs.doAs(t, "GET", "/v1/cases", "", user("zoe"))
	if code != 200 {
		t.Fatalf("list: %d %v", code, out)
	}
	rows := out["cases"].([]any)
	if len(rows) != 2*listViewWorkers+3 {
		t.Fatalf("rows = %d", len(rows))
	}
	prev := ""
	for _, raw := range rows {
		at, _ := raw.(map[string]any)["created_at"].(string)
		if prev != "" && at > prev {
			t.Fatalf("not newest first: %s after %s", at, prev)
		}
		prev = at
	}
}

type slowHeaders struct {
	*store.Memory
	mu        sync.Mutex
	open, max int
}

func (s *slowHeaders) PrivacyHeader(ctx context.Context, id string) (store.PrivacyHeader, error) {
	s.mu.Lock()
	s.open++
	if s.open > s.max {
		s.max = s.open
	}
	s.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	s.mu.Lock()
	s.open--
	s.mu.Unlock()
	return s.Memory.PrivacyHeader(ctx, id)
}

// Live on undelabs.dev (#1157): 22 rows took 13 s because only 8 row views
// ran at once, three waves of slow store reads.
func TestCaseListBuildsATypicalListInOneWave(t *testing.T) {
	slow := &slowHeaders{}
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		slow.Memory = d.Cases.(*store.Memory)
		d.Cases = slow
		enableWorkflowPrivacy(t, d)
	})
	const n = 22
	for i := 0; i < n; i++ {
		if code, out := hs.doAs(t, "POST", "/v1/cases/predict", heatGunBody(t), user("zoe")); code != 201 {
			t.Fatalf("predict: %d %v", code, out)
		}
	}
	slow.mu.Lock()
	slow.max = 0
	slow.mu.Unlock()
	if code, out := hs.doAs(t, "GET", "/v1/cases", "", user("zoe")); code != 200 {
		t.Fatalf("list: %d %v", code, out)
	}
	if slow.max < n {
		t.Fatalf("at most %d row reads ran at once, want all %d", slow.max, n)
	}
}

// #1157: each list row compiled the whole case, plan included, for one line.
// 22 rows took 13 s live.
func TestListRowViewCompilesOnlyWhatTheRowShows(t *testing.T) {
	c := store.Case{ID: "case_row000000001", DisplayName: "Gas grill", Facts: "Long facts naming Tarquin Oddleigh.",
		Product: &domain.Product{Name: "Gas grill", Description: "Made by Quillfeather Holdings"},
		Plan:    &planner.Result{}, Chat: []store.ChatTurn{{}}}
	got := listRowCase(c)
	if got.Plan != nil || got.Chat != nil || got.Facts != "" || got.Product.Description != "" {
		t.Fatalf("list row compiles more than it shows: %+v", got)
	}
	if got.Product.Name != "Gas grill" || got.DisplayName != "Gas grill" || got.ID != c.ID {
		t.Fatalf("list row lost what it shows: %+v", got)
	}
}
