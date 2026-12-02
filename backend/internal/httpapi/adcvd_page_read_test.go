package httpapi

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/adcvd"
)

// #1259: a signed-in page read does not wait for the AD/CVD check, which
// the pages do not show; the check goes on and a later read gets it.
func TestPageReadDoesNotWaitForTheADCVDCheck(t *testing.T) {
	withCaseTimes(t, 20*time.Second, 120*time.Second)
	e := newPrivacyReadEnv(t)
	c := e.newCase(t, "c1", "o1")
	r := httptest.NewRequest("GET", "/v1/cases/"+c.ID, nil)
	r.Pattern = "GET /v1/cases/{id}"
	r.SetPathValue("id", c.ID)
	next, end, err := e.a.privacyView(r, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	res := e.a.adcvdCaseScopeFirst(c, context.WithValue(next.Context(), adcvdPageReadKey{}, true))
	end()
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("page read waited %v", took)
	}
	if st, why := partOf(t, res); st != adcvd.StatusNotChecked || why != adcvdCasePending {
		t.Fatalf("page read = %s %q, want still being checked", st, why)
	}
	e.await(t, e.model.entered, "the background check")
	close(e.model.gate)
	e.await(t, e.finished, "the check to end")
	if st, _ := partOf(t, e.read(t, c, false)); st != adcvd.StatusPossible {
		t.Fatalf("next read = %s, want the finished answer", st)
	}
}
