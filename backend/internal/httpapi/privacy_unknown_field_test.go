package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrivacyErrorNamesAnUnknownRequestField(t *testing.T) {
	cases := map[string]struct {
		status  int
		message string
		want    string
	}{
		"snake field": {400, `invalid input: request body: json: unknown field "source_expires_at"`, `unknown field "source_expires_at"`},
		// #1286: a fixed field code, never the quoted name.
		"free text field": {400, `invalid input: request body: json: unknown field "Jane Doe"`, "invalid input: body:unknown_field"},
		"not a 400":       {422, `json: unknown field "source_expires_at"`, "the request could not be completed safely"},
		"other message":   {400, "invalid input: Tarquin Oddleigh", "the request could not be completed safely"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf := newPrivacyBuffer()
			buf.status = c.status
			_ = json.NewEncoder(&buf.body).Encode(map[string]any{"code": "invalid_input", "message": c.message})
			w := httptest.NewRecorder()
			(&api{}).flushPrivacyResponse(w, httptest.NewRequest(http.MethodPost, "/v1/cases/predict", nil), buf)
			var got map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got["message"] != c.want || got["code"] != "invalid_input" {
				t.Fatalf("got %v", got)
			}
		})
	}
}
