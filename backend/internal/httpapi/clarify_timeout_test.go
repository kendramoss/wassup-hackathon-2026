package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/clarify"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// stuckClarifier never answers on its own: it returns only when its context
// ends, as a queued or slow model call would.
type stuckClarifier struct{ deadline bool }

func (s *stuckClarifier) Review(ctx context.Context, _ string, _ domain.Prediction, _ []domain.Ruling) (clarify.Result, error) {
	_, s.deadline = ctx.Deadline()
	<-ctx.Done()
	return clarify.Result{}, ctx.Err()
}

// #1263: the optional "what Customs may ask" review has its own deadline, so
// a slow one saves the case without questions instead of holding it back.
func TestClarifyTimeoutDoesNotHoldTheAnswer(t *testing.T) {
	stuck := &stuckClarifier{}
	hs := newHarnessWith(t, "substantial_transformation", func(d *Deps) {
		d.Clarifier = stuck
		d.ClarifyTimeout = 50 * time.Millisecond
	})
	hs.engine.conf = 0.8
	start := time.Now()
	code, out := hs.do(t, "POST", "/v1/cases/predict", `{"date":"2026-01-01","facts":"A bicycle helmet: ABS shell moulded in Taiwan, assembled in China."}`)
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("predict took %s; the clarify deadline should end it", took)
	}
	if !stuck.deadline {
		t.Error("clarify ran without a deadline")
	}
	if out["clarify"] != nil {
		t.Errorf("clarify = %v, want none after a timeout", out["clarify"])
	}
	if tr := out["triage"].(map[string]any); tr["route"] != "needs_review" {
		t.Errorf("triage = %v, want needs_review", tr)
	}
	if p, _ := out["prediction"].(map[string]any); p == nil || p["origin_country"] == "" {
		t.Errorf("the answer is kept: %v", out["prediction"])
	}
}
