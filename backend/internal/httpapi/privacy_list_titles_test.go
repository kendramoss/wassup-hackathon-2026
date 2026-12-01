package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// #1152: the signed-in results cards showed [PERSON_…] and [COMPANY_…]
// tokens in place of the product name.
func TestCaseListShowsTheRealProductName(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		t.Run(map[bool]string{false: "own", true: "pinned"}[pinned], func(t *testing.T) { listTitle(t, pinned) })
	}
}

func listTitle(t *testing.T, pinned bool) {
	hs, _, mem := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
	})
	var body map[string]any
	_ = json.Unmarshal([]byte(heatGunBody(t)), &body)
	body["product"].(map[string]any)["name"] = "Bellweather Ostrander gas heater"
	raw, _ := json.Marshal(body)
	code, out := hs.doAs(t, "POST", "/v1/cases/predict", string(raw), user("zoe"))
	if code != 201 {
		t.Fatalf("predict: %d %v", code, out)
	}
	id, _ := out["id"].(string)
	viewer := user("zoe")
	if pinned {
		c, err := mem.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		c.Pinned = true
		if err := mem.Put(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		viewer = user("amy")
	}
	code, out = hs.doAs(t, "GET", "/v1/cases", "", viewer)
	if code != 200 {
		t.Fatalf("list: %d %v", code, out)
	}
	for _, r := range out["cases"].([]any) {
		row := r.(map[string]any)
		if row["id"] != id {
			continue
		}
		for _, k := range []string{"display_name", "product_name"} {
			v, _ := row[k].(string)
			if v != "Bellweather Ostrander gas heater" {
				t.Errorf("%s = %q", k, v)
			}
		}
		return
	}
	t.Fatalf("case missing from list: %v", out)
}

const brandedName = "Tarquin Oddleigh gas heater by Quillfeather Holdings Ltd"

func hasToken(s string) bool {
	return strings.Contains(s, "[PERSON_") || strings.Contains(s, "[COMPANY_")
}

func brandedCase(t *testing.T, hs harness, who map[string]string) string {
	t.Helper()
	var body map[string]any
	_ = json.Unmarshal([]byte(heatGunBody(t)), &body)
	body["product"].(map[string]any)["name"] = brandedName
	raw, _ := json.Marshal(body)
	code, out := hs.doAs(t, "POST", "/v1/cases/predict", string(raw), who)
	if code != 201 {
		t.Fatalf("predict: %d %v", code, out)
	}
	return out["id"].(string)
}

func listNames(t *testing.T, hs harness, who map[string]string) []string {
	t.Helper()
	code, out := hs.doAs(t, "GET", "/v1/cases", "", who)
	if code != 200 {
		t.Fatalf("list: %d %v", code, out)
	}
	var names []string
	for _, r := range out["cases"].([]any) {
		names = append(names, r.(map[string]any)["display_name"].(string))
	}
	return names
}

// #1152: the real name goes only to an authorized signed-in person: the case's
// owner or workspace, or a signed-in user reading a shared pinned case. A
// visitor (signed-out browser) sees its own case with tokens; an API key and
// another signed-in user do not see the case at all; the model audience, even
// under the admin token, gets tokens. Nobody here gets the real name.
func TestProtectedAudiencesNeverSeeTheProductName(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	secret, _, _ := keys.Issue(context.Background(), "machine", 100)
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.CaseOwnership, d.APIKeys = true, keys
		enableWorkflowPrivacy(t, d)
	})
	visitor := map[string]string{"X-Visitor-ID": "visitor-aaaaaaaaaaaaaaaa"}
	brandedCase(t, hs, visitor)
	brandedCase(t, hs, user("zoe"))
	raw := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	leaks := func(s string) bool { return strings.Contains(s, "Oddleigh") || strings.Contains(s, "Quillfeather") }

	names := listNames(t, hs, visitor)
	if len(names) != 1 || !hasToken(names[0]) || leaks(names[0]) || !strings.Contains(names[0], "gas heater by") {
		t.Errorf("visitor list = %v, want its own case, tokenized", names)
	}
	if names := listNames(t, hs, map[string]string{"X-API-Key": secret}); len(names) != 0 {
		t.Errorf("api key sees cases it does not own: %v", names)
	}
	if names := listNames(t, hs, user("amy")); len(names) != 0 {
		t.Errorf("another user sees cases: %v", names)
	}

	req := httptest.NewRequest("GET", "/v1/cases", nil)
	req.Header.Set("X-Admin-Token", testAdmin)
	req = req.WithContext(confidential.WithModelAudience(req.Context()))
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	rows, _ := out["cases"].([]any)
	if rec.Code != 200 || len(rows) != 2 || !hasToken(raw(rows)) || leaks(rec.Body.String()) {
		t.Errorf("model audience under the admin token = %d, %d rows: %s", rec.Code, len(rows), rec.Body.String())
	}
}

// The public examples carry catalog titles and no protected values.
func TestPublicExampleTitlesAreCatalogText(t *testing.T) {
	hs, _, _ := teamsHarness(t, func(d *Deps) { enableWorkflowPrivacy(t, d) })
	code, out := hs.doAs(t, "GET", "/v1/demos", "", nil)
	if code != 200 {
		t.Fatalf("demos: %d", code)
	}
	raw, _ := json.Marshal(out)
	if hasToken(string(raw)) {
		t.Errorf("example titles carry tokens: %.300s", raw)
	}
}

func TestSignedOutListIsRefusedUnderStrictAuth(t *testing.T) {
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
	})
	brandedCase(t, hs, user("zoe"))
	code, out := hs.doAs(t, "GET", "/v1/cases", "", map[string]string{"X-Visitor-ID": "visitor-aaaaaaaaaaaaaaaa"})
	raw, _ := json.Marshal(out)
	if code != 401 || strings.Contains(string(raw), "Oddleigh") || hasToken(string(raw)) {
		t.Errorf("signed-out list = %d %s", code, raw)
	}
}
