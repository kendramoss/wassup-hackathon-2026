package duty

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A refused live search (the CDN's 403) answers from the saved copy for a
// saved subheading, with the MFN-only caveat; others still fail (2 Dec).
func TestLiveFallsBackToSavedCopy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Forbidden", http.StatusForbidden)
	}))
	defer srv.Close()
	l := NewLive("t", time.Hour, time.Second)
	l.BaseURL = srv.URL
	m, err := l.MFN(context.Background(), "7321.11.10")
	if err != nil || m.Rate == nil || *m.Rate != 0.057 || !m.MFNOnly || !m.Live {
		t.Fatalf("saved 7321.11.10: %+v %v", m, err)
	}
	if m2, err := l.MFN(context.Background(), "8516.31.0000"); err != nil || m2.Rate == nil || *m2.Rate != 0.039 {
		t.Fatalf("saved 8516.31: %+v %v", m2, err)
	}
	if m3, err := l.MFN(context.Background(), "8504.40.95"); err != nil || m3.Rate == nil || *m3.Rate != 0 {
		t.Fatalf("saved Free: %+v %v", m3, err)
	}
	if _, err := l.MFN(context.Background(), "8471.30.01"); err == nil {
		t.Fatal("an unsaved subheading must still fail")
	}
}
