package httpapi

import (
	"strings"
	"testing"
)

func TestPrivacyAutoBarNeedsHigherConfidenceWhenNamesAreHidden(t *testing.T) {
	cases := []struct {
		name  string
		facts string
		conf  float64
		route string
	}{
		{"hidden names, below the privacy bar", factsWithParties, 0.95, "needs_review"},
		{"hidden names, at the privacy bar", factsWithParties, PrivacyFastPath, "auto"},
		{"nothing hidden, normal bar", "Cordless drill. Motor and gearbox made in China, final assembly in Thailand.", 0.95, "auto"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
				enableWorkflowPrivacy(t, d)
				d.Engine = &fakeEngine{conf: tc.conf}
			})
			code, out := hs.do(t, "POST", "/v1/cases/predict", predictBodyWith(tc.facts))
			if code != 201 {
				t.Fatalf("predict %d %v", code, out)
			}
			tr, _ := out["triage"].(map[string]any)
			if (tc.route == "auto") != (tr["route"] == "auto") {
				t.Fatalf("route = %v (%v), want %s", tr["route"], tr["reason"], tc.route)
			}
			if tc.route == "needs_review" && !strings.Contains(tr["reason"].(string), "hidden") {
				t.Fatalf("reason does not say why: %v", tr["reason"])
			}
		})
	}
}

func TestPrivacyAutoBarIsOffWithoutPrivacy(t *testing.T) {
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.Engine = &fakeEngine{conf: 0.95}
	})
	code, out := hs.do(t, "POST", "/v1/cases/predict", predictBodyWith(factsWithParties))
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	if tr, _ := out["triage"].(map[string]any); tr["route"] != "auto" {
		t.Fatalf("route = %v (%v), want auto", tr["route"], tr["reason"])
	}
}
