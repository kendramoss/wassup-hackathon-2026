package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/logsafe"
)

// #1240: the heat gun parts list as Check a product sends it, with a part name
// that still carries the scan reader's "[unclear]" marker.
var heatGunScanParts = []string{"power cord", "wiring", "HG-5004", "back cover", "[unclear] ring, heat insulator and fasteners"}

func heatGunScanBody(family string) map[string]any {
	var comps []map[string]any
	facts := "Product: Heat gun.\n\nParts:\n"
	for _, n := range heatGunScanParts {
		comps = append(comps, map[string]any{"name": n, "made_in": "China"})
		facts += "- " + n + ": made in China\n"
	}
	facts += "\nOperations:\n- Final assembly at Assembly plant, Thailand\n\nPlants:\n- Assembly plant, Thailand\n"
	b := map[string]any{
		"date": "2026-12-02", "jurisdiction": "us", "display_name": "Heat gun",
		"product": map[string]any{
			"name":       "Heat gun",
			"plants":     []map[string]any{{"id": "p1", "name": "Assembly plant", "country": "Thailand"}},
			"components": comps,
			"operations": []map[string]any{{"name": "Final assembly", "plant": "p1"}},
		},
	}
	if family == "" {
		b["facts"] = facts // the page writes facts when no family applies
	} else {
		b["family"] = family
	}
	return b
}

func TestPredictAcceptsAScanPartNameWithUnreadText(t *testing.T) {
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(llm.FakeText(emptyTextAnswer), "engine")
		d.Extractor = extract.New(guarded, "m")
		d.Engine = &importCapture{m: guarded, base: &fakeEngine{conf: .97}}
	})
	for _, fam := range []string{"", "motorised_tools_small_appliances"} {
		for _, market := range []string{"us", "eu", "uk", "jp"} {
			b := heatGunScanBody(fam)
			b["jurisdiction"] = market
			if c, out := hs.doAs(t, "POST", "/v1/cases/predict", stringMustJSON(b), user("zoe")); c != http.StatusCreated {
				t.Errorf("family %q, %s: %d %v", fam, market, c, out)
			}
		}
	}
}

func TestInvalidReasonNamesFieldAndProblemOnly(t *testing.T) {
	for msg, want := range map[string]string{
		`invalid input: components[4]: unknown plant "Zephyrine works"`:                    "components[4].plant:unknown",
		`invalid input: components[0]: name is required; operations[2]: unknown plant ""`:  "components[0].name:required+operations[2].plant:unknown",
		`invalid input: family "Tarquin" has no template; known: a, b`:                     "family:unknown",
		`invalid input: at least one component is required`:                                "components:empty",
		`unknown field "supplier_nmae"`:                                                    "body:unknown_field",
		`invalid input: request body: json: cannot unmarshal number`:                       "body:invalid",
		`invalid input: components[1]: hts "Oddleigh" is not an HTS heading or subheading`: "components[1].hts:invalid",
		`invalid input: move_key "led@zephyrine_plant" is not in the last plan search`:     "move_key:not_found",
		`invalid input: move_key "led@zephyrine_plant": run a plan search first`:           "plan:missing",
		`invalid input: move_key "led@zephyrine_plant" was rejected (no_supporting_precedent); only shown plans or plans below the confidence bar can be drafted`: "move_key:rejected",
		`invalid input: target "Zephyrine" is not in the latest country comparison; compare it again, then draft`:                                                 "target:not_compared",
		`invalid input: something Zephyrine said`: "other",
	} {
		got := invalidReason(msg)
		if got != want {
			t.Errorf("%q -> %q, want %q", msg, got, want)
		}
		if _, ok := invalidReasonRule(slog.StringValue(got)); !ok {
			t.Errorf("%q does not pass its own log rule", got)
		}
	}
	for _, bad := range []string{`family:unknown "x"`, "Zephyrine Holdings", "components[1].name:required x"} {
		if _, ok := invalidReasonRule(slog.StringValue(bad)); ok {
			t.Errorf("the log rule lets %q through", bad)
		}
	}
}

func TestInvalidInputLogsItsReasonUnderThePolicy(t *testing.T) {
	before := suiteHandler.Stats()
	var logs bytes.Buffer
	for _, lg := range []*slog.Logger{slog.New(suiteHandler), slog.New(slog.NewTextHandler(&logs, nil))} {
		a := &api{d: Deps{Logger: lg}}
		r := httptest.NewRequest(http.MethodPost, "/v1/cases/predict", nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, logsafe.RequestRef("", nil)))
		r.Pattern = "POST /v1/cases/predict"
		err := &domain.ValidationError{Problems: []string{`components[4]: unknown plant "Zephyrine works"`}}
		if status, code, _ := a.errorFor(r, err); status != http.StatusBadRequest || code != "invalid_input" || !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("%d %s", status, code)
		}
	}
	if after := suiteHandler.Stats(); after != before {
		t.Fatalf("the log policy masked or dropped the invalid input log: %+v", after)
	}
	if !strings.Contains(logs.String(), "invalid_reason=components[4].plant:unknown") || strings.Contains(logs.String(), "Zephyrine") {
		t.Fatalf("log: %s", logs.String())
	}
}
