package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/familycheck"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

type strictFamily struct{}

func (strictFamily) Check(context.Context, string) (familycheck.Result, error) {
	return familycheck.Result{Family: "motorised_tools_small_appliances", Confidence: 0.9, Reason: "Motor and housing."}, nil
}

func strictHarness(t *testing.T) harness {
	return newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		d.Family = strictFamily{}
		d.StrictAuth = true
	})
}

// #1137: the deploy smoke test calls family-check with a Cloud Run invoker
// token, which is not a verified user, under STRICT_AUTH=on.
func TestStrictAuthStatelessFamilyCheckMatchesTheDeploySmokeTest(t *testing.T) {
	long := strings.Repeat("a", 2001)
	cases := []struct {
		name, body string
		code       int
		errCode    string
	}{
		{"supported", `{"text":"hair dryer with a motor, heating coil and moulded plastic housing"}`, 200, ""},
		{"hair dryer", `{"text":"hair dryer"}`, 200, ""},
		{"blank text", `{"text":"   "}`, 400, "invalid_input"},
		{"not JSON", `text=hair dryer`, 400, "invalid_input"},
		{"unknown field", `{"text":"hair dryer","family":"led_lights"}`, 400, "invalid_input"},
		{"2001 characters", `{"text":"` + long + `"}`, 400, "invalid_input"},
	}
	for _, hdr := range []map[string]string{nil, {"Authorization": "Bearer invoker-id-token"}} {
		hs := strictHarness(t)
		for _, c := range cases {
			code, out := hs.doAs(t, "POST", "/v1/products/family-check", c.body, hdr)
			if code != c.code || (c.errCode != "" && out["code"] != c.errCode) {
				t.Errorf("%s (auth=%v): %d %v, want %d %s", c.name, hdr != nil, code, out, c.code, c.errCode)
			}
			if c.code == 200 {
				if r, _ := out["result"].(map[string]any); r["family"] != "motorised_tools_small_appliances" {
					t.Errorf("%s: result %v", c.name, out)
				}
			}
		}
	}
}

func TestStrictAuthStatelessHelpersAreNotRefusedForUnverifiedCallers(t *testing.T) {
	hs := strictHarness(t)
	for _, path := range []string{"/v1/products/hts-suggest", "/v1/products/parts-hts-suggest", "/v1/products/cost-estimate", "/v1/products/money-prefill", "/v1/products/extract", "/v1/products/import"} {
		code, out := hs.do(t, "POST", path, `{}`)
		if code == 422 || code == 401 {
			t.Errorf("%s: %d %v", path, code, out)
		}
	}
}

// Privacy protection still applies to a stateless helper: only the verified
// user and case-creation requirement is dropped.
func TestStrictAuthStatelessHelperStillSealsPartyNames(t *testing.T) {
	var raw *llm.Fake
	var family *capturedFamily
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		raw = llm.FakeText("ok")
		family = &capturedFamily{model: d.Privacy.GuardModel(raw, "capture")}
		d.Family = family
		d.StrictAuth = true
	})
	code, out := hs.do(t, "POST", "/v1/products/family-check", `{"text":"Contact: Tarquin Oddleigh at contact@example.test. Cotton from Vietnam woven in Thailand."}`)
	if code != 200 || len(raw.Calls()) != 1 {
		t.Fatalf("%d %v calls=%d", code, out, len(raw.Calls()))
	}
	payload := stringMustJSON(raw.Calls()[0])
	for _, secret := range []string{"Oddleigh", "contact@example.test"} {
		if strings.Contains(payload, secret) || strings.Contains(family.input, secret) {
			t.Fatalf("private value %q reached the provider", secret)
		}
	}
}

// Routes that save a case keep the verified-user requirement.
func TestStrictAuthSavedCaseRoutesStillRefuseUnverifiedCallers(t *testing.T) {
	hs := newHarnessWith(t, "substantial_transformation", func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		d.StrictAuth = true
	})
	// The site shows "sign in" only for 401 unauthenticated; a 422 read as
	// "the check did not finish" to a signed-out visitor.
	code, out := hs.do(t, "POST", "/v1/cases/predict", heatGunBody(t))
	if code != 401 || out["code"] != "unauthenticated" {
		t.Fatalf("unverified predict: %d %v, want 401 unauthenticated", code, out)
	}
	code, out = hs.doAs(t, "POST", "/v1/cases/predict", heatGunBody(t), map[string]string{"X-Admin-Token": testAdmin})
	if code != 201 {
		t.Fatalf("admin predict: %d %v", code, out)
	}
	id, _ := out["id"].(string)
	if code, out = hs.do(t, "GET", "/v1/cases/"+id, ""); code == 200 {
		t.Fatalf("unverified read of a saved case: %d %v", code, out)
	}
}
