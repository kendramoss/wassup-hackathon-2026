package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func getStatus(t *testing.T, s *StatusPage) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestStatusPageCachesChecksAndHidesErrors(t *testing.T) {
	var runs atomic.Int32
	var now atomic.Int64
	now.Store(time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC).Unix())
	s := &StatusPage{
		Checks: []HealthCheck{
			{Name: "case_store", Run: func(context.Context) error { runs.Add(1); return nil }},
			{Name: "model", Run: func(context.Context) error { return errors.New("provider secret detail") }},
		},
		Every: time.Minute,
		SLOs:  DefaultSLOs,
		Now:   func() time.Time { return time.Unix(now.Load(), 0) },
	}
	first := getStatus(t, s)
	if first["status"] != "degraded" {
		t.Fatalf("first answer %v, want degraded from the first snapshot", first["status"])
	}
	for i := 0; i < 20; i++ {
		getStatus(t, s)
	}
	if runs.Load() != 1 {
		t.Fatalf("checks ran %d times within the interval, want 1", runs.Load())
	}
	out := getStatus(t, s)
	if out["status"] != "degraded" {
		t.Fatalf("status %v, want degraded", out["status"])
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "secret") {
		t.Fatal("a check error reached the public status")
	}
	if len(out["slos"].([]any)) != len(DefaultSLOs) {
		t.Fatal("SLOs missing")
	}
	now.Add(120)
	getStatus(t, s)
	waitFor(t, func() bool { return runs.Load() == 2 })
}

func TestStatusPageColdFirstRequestWaitsForSnapshot(t *testing.T) {
	s := &StatusPage{Checks: []HealthCheck{
		{Name: "case_store", Run: func(context.Context) error { time.Sleep(100 * time.Millisecond); return nil }},
	}}
	out := getStatus(t, s)
	if out["status"] != "operational" {
		t.Fatalf("cold first answer %v, want operational", out["status"])
	}
	if out["checked_at"] == nil {
		t.Fatal("no checked_at on first answer")
	}
}

func TestStatusPageColdFailureIsNotOperational(t *testing.T) {
	s := &StatusPage{Checks: []HealthCheck{
		{Name: "case_store", Run: func(context.Context) error { return errors.New("down") }},
	}}
	if out := getStatus(t, s); out["status"] != "degraded" {
		t.Fatalf("failing check answered %v, want degraded", out["status"])
	}
}

func TestStatusPageSlowSnapshotStaysUnknownWithinBound(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	s := &StatusPage{FirstWait: 50 * time.Millisecond, Checks: []HealthCheck{
		{Name: "model", Run: func(context.Context) error { <-release; return nil }},
	}}
	start := time.Now()
	out := getStatus(t, s)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("waited %v, want bounded", d)
	}
	if out["status"] != "unknown" {
		t.Fatalf("slow snapshot answered %v, want unknown, never operational", out["status"])
	}
}

func TestStatusPageNoChecksIsOperationalImmediately(t *testing.T) {
	s := &StatusPage{}
	if out := getStatus(t, s); out["status"] != "operational" {
		t.Fatalf("got %v", out["status"])
	}
}

func TestStatusPageCanceledFirstRequestReturnsUnknown(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	s := &StatusPage{FirstWait: time.Minute, Checks: []HealthCheck{
		{Name: "model", Run: func(context.Context) error { <-release; return nil }},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/status", nil).WithContext(ctx))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["status"] != "unknown" {
		t.Fatalf("canceled request answered %v, want unknown", out["status"])
	}
}

func TestStatusPageConcurrentColdRequestsShareOneRefresh(t *testing.T) {
	var runs atomic.Int32
	gate := make(chan struct{})
	s := &StatusPage{FirstWait: time.Minute, Checks: []HealthCheck{
		{Name: "case_store", Run: func(context.Context) error { runs.Add(1); <-gate; return nil }},
	}}
	const n = 8
	res := make(chan string, n)
	for i := 0; i < n; i++ {
		go func() {
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/status", nil))
			var out map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			st, _ := out["status"].(string)
			res <- st
		}()
	}
	waitFor(t, func() bool { return runs.Load() == 1 })
	close(gate)
	for i := 0; i < n; i++ {
		if st := <-res; st != "operational" {
			t.Fatalf("request %d answered %q, want operational", i, st)
		}
	}
	if runs.Load() != 1 {
		t.Fatalf("checks ran %d times, want 1", runs.Load())
	}
}

func TestStatusPageFirstWait(t *testing.T) {
	for _, tc := range []struct {
		in, want time.Duration
	}{
		{0, 2 * time.Second},
		{-time.Second, 0},
		{50 * time.Millisecond, 50 * time.Millisecond},
	} {
		if got := (&StatusPage{FirstWait: tc.in}).firstWait(); got != tc.want {
			t.Errorf("FirstWait %v: got %v, want %v", tc.in, got, tc.want)
		}
	}
}
