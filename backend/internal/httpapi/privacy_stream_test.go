package httpapi

import (
	"fmt"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivacyStreamRefusalStaysInSSEAndStopsLaterEvents(t *testing.T) {
	d := Deps{Cases: store.NewMemory()}
	enableWorkflowPrivacy(t, &d)
	a := &api{d: d}
	r := httptest.NewRequest("POST", "/v1/cases/predict", nil)
	next, end, _, e := a.beginPrivacy(r, map[string]any{})
	if e != nil {
		t.Fatal(e)
	}
	defer end()
	out := httptest.NewRecorder()
	a.privacyHandlerOutput(out, next, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "event: stage\ndata: {\"status\":\"started\"}\n\n")
		w.(http.Flusher).Flush()
		_, _ = fmt.Fprint(w, "event: done\ndata: {\"facts\":\"[PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]\"}\n\n")
		w.(http.Flusher).Flush()
		_, _ = fmt.Fprint(w, "event: late\ndata: {\"late_marker\":true}\n\n")
		w.(http.Flusher).Flush()
	})
	body := out.Body.String()
	if !strings.Contains(body, "event: error") || strings.Contains(body, "late_marker") || strings.Contains(body, "PERSON_") {
		t.Fatalf("unsafe/broken stream %s", body)
	}
}
func TestPrivacyStreamFlushesSanitizedEventsBeforeWorkflowCompletes(t *testing.T) {
	d := Deps{Cases: store.NewMemory()}
	enableWorkflowPrivacy(t, &d)
	a := &api{d: d}
	r := httptest.NewRequest("POST", "/v1/cases/predict", nil)
	r.Pattern = "POST /v1/cases/predict"
	next, end, _, e := a.beginPrivacy(r, map[string]any{})
	if e != nil {
		t.Fatal(e)
	}
	defer end()
	out := httptest.NewRecorder()
	a.privacyHandlerOutput(out, next, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "event: stage\ndata: {\"message\":\"Contact: Tarquin Oddleigh\"}\n\n")
		w.(http.Flusher).Flush()
		if out.Body.Len() == 0 {
			t.Fatal("privacy buffered all progress until completion")
		}
		if strings.Contains(out.Body.String(), "Oddleigh") {
			t.Fatal("stream exposed raw identity")
		}
	})
}
