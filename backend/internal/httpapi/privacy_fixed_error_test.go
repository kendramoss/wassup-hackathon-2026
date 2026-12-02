package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// #1286: errors that pass the privacy layer say what went wrong from fixed
// words and field codes only, never the handler's message.
func TestPrivacyErrorsSayWhatWentWrong(t *testing.T) {
	cases := map[string]struct {
		status        int
		code, message string
		want          string
	}{
		"required field": {400, "invalid_input", `invalid input: components[2]: name is required; product name is required`, "invalid input: components[2].name:required; product.name:required"},
		"private text":   {400, "invalid_input", `invalid input: components[0]: unknown plant "Jane's workshop"`, "invalid input: components[0].plant:unknown"},
		"unrecognised":   {400, "invalid_input", "invalid input: Tarquin Oddleigh", "the request could not be completed safely"},
		"no key":         {401, "unauthenticated", "missing bearer token for Jane", "sign in, or send a valid API key as Authorization: Bearer op_...; a wrong, revoked or turned-off key gets this answer"},
		"not found":      {404, "not_found", "case case_123 of Jane not found", "not found: no such route, or no such record that you can open"},
		"forbidden":      {403, "forbidden", "Jane is a viewer", "your role or API key does not allow this request"},
		"other 4xx":      {409, "conflict", "Jane's case changed", "the request could not be completed safely"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf := newPrivacyBuffer()
			buf.status = c.status
			_ = json.NewEncoder(&buf.body).Encode(map[string]any{"code": c.code, "message": c.message})
			w := httptest.NewRecorder()
			(&api{}).flushPrivacyResponse(w, httptest.NewRequest(http.MethodPost, "/v1/cases/predict", nil), buf)
			if strings.Contains(w.Body.String(), "Jane") || strings.Contains(w.Body.String(), "Tarquin") {
				t.Fatalf("request text in the response: %s", w.Body.String())
			}
			var got map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got["message"] != c.want || got["code"] != c.code || w.Code != c.status {
				t.Fatalf("got %d %v", w.Code, got)
			}
		})
	}
}
