package httpapi

import (
	"net/http"
	"testing"
)

// The public pages (Examples, a demo, a ruling) must load for a visitor who
// is not signed in while product privacy is on, as it is in production
// (#1146: #1002 turned privacy on and the Examples page went empty).
func TestPublicReadsWorkWithPrivacyOn(t *testing.T) {
	hs := newHarnessWith(t, "general", func(d *Deps) { enableWorkflowPrivacy(t, d) })
	code, body := hs.do(t, "GET", "/v1/demos", "")
	if code != http.StatusOK {
		t.Fatalf("GET /v1/demos = %d %v, want 200", code, body)
	}
	rows, _ := body["demos"].([]any)
	if len(rows) == 0 {
		t.Fatalf("GET /v1/demos returned no demos: %v", body)
	}
	id, _ := rows[0].(map[string]any)["id"].(string)
	if code, body := hs.do(t, "GET", "/v1/demos/"+id, ""); code != http.StatusOK {
		t.Fatalf("GET /v1/demos/%s = %d %v, want 200", id, code, body)
	}
}
