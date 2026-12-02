package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// #1286: a plain API error that passes the privacy layer says what it means,
// from the status, the code and fixed field codes, never the request's text.
func TestPrivacyErrorsSayWhatTheyMean(t *testing.T) {
	cases := map[string]struct {
		status        int
		code, message string
		want          string
		fields        []string
	}{
		"missing fields": {400, "invalid_input", "invalid input: components[2]: name is required; product name is required", "invalid input: components[2].name:required, product.name:required", []string{"components[2].name:required", "product.name:required"}},
		"private value":  {400, "invalid_input", `invalid input: components[0]: unknown plant "Jane's workshop"`, "invalid input: components[0].plant:unknown", []string{"components[0].plant:unknown"}},
		"unrecognised":   {400, "invalid_input", "invalid input: Tarquin Oddleigh", "invalid input", nil},
		"no key":         {401, "unauthenticated", "no key for Jane", "sign in, or send a valid API key", nil},
		"bad key":        {401, "unauthorized", "key of Jane is off", "sign in, or send a valid API key", nil},
		"role":           {403, "forbidden", "Jane is a viewer", "your role or API key does not allow this", nil},
		"not found":      {404, "not_found", "case of Jane not found", "not found", nil},
		"no route":       {404, "", "", "not found", nil},
		"conflict":       {409, "conflict", "Jane's case changed", "the request could not be completed safely", nil},
		"privacy":        {422, "privacy_blocked", "Jane", "the request could not be completed safely", nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			buf := newPrivacyBuffer()
			buf.status = c.status
			if c.code != "" {
				_ = json.NewEncoder(&buf.body).Encode(map[string]any{"code": c.code, "message": c.message})
			} else {
				buf.body.WriteString("404 page not found\n")
			}
			w := httptest.NewRecorder()
			(&api{}).flushPrivacyResponse(w, httptest.NewRequest(http.MethodPost, "/v1/cases/predict", nil), buf)
			if s := w.Body.String(); strings.Contains(s, "Jane") || strings.Contains(s, "Tarquin") {
				t.Fatalf("request text in the answer: %s", s)
			}
			var got struct {
				Code    string `json:"code"`
				Message string `json:"message"`
				Details struct {
					Fields []string `json:"fields"`
				} `json:"details"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if w.Code != c.status || got.Message != c.want || strings.Join(got.Details.Fields, ",") != strings.Join(c.fields, ",") {
				t.Fatalf("got %d %+v", w.Code, got)
			}
			if c.code != "" && got.Code != c.code {
				t.Fatalf("code %q, want %q", got.Code, c.code)
			}
		})
	}
}
