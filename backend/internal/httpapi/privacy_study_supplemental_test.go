package httpapi

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpengine"
)

func TestPrivacySupplementalSpecialistDispatchUsesActualEngines(t *testing.T) {
	rows, err := readStudySupplemental()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, row := range rows {
		if row.Route != "japan" && row.Route != "pharma" && row.Route != "textile" && row.Route != "part102" {
			continue
		}
		t.Run(row.ID, func(t *testing.T) {
			var originalLegal map[string]any
			var originalSchema any
			var originalMax any
			for _, mode := range []string{"original", "automatic_tokenization", "stronger_minimization"} {
				t.Run(mode, func(t *testing.T) {
					m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
						if row.Route == "japan" {
							writeStudyGatewayText(w, `{"outcome":"undetermined","criterion":"NONE","origin_country":"","deciding_rule":"Recorded rule context","confidence":0.5,"reasoning":"Offline compatibility response; materials need confirmation.","cited_rulings":[]}`)
							return
						}
						answerGateway(w)
					})
					m.cfg.MaxCellAttempts = 8
					m.cfg.MaxOutputTokens = 8192
					result, err := runStudySupplementalCell(t, row, mode, 0, m)
					if err != nil {
						t.Fatal(err)
					}
					outcome := "answered"
					if row.Route == "japan" {
						outcome = "abstained"
					}
					if result.Outcome != outcome || len(*m.captureForTest) == 0 || mode != "original" && result.HTTPStatus != 201 {
						t.Fatalf("route not actually executed with typed outcome: %+v", result)
					}
					all := ""
					for _, attempt := range *m.captureForTest {
						all += attempt.RequestBody
					}
					if mode == "original" {
						if !strings.Contains(all, "route@suppl.example.com") || !strings.Contains(all, "Quencrest") {
							t.Fatal("original source contact was silently minimized")
						}
					} else if strings.Contains(all, "Zevral") || strings.Contains(all, "Quencrest") || strings.Contains(all, "route@suppl.example.com") {
						t.Fatal("protected party escaped SDK")
					}
					wantVersion := map[string]string{"japan": jpengine.PromptVersion, "pharma": engine.PharmaVersion + "+" + engine.MissingFactVersion + "+one-country", "textile": engine.TextileVersion2 + "+" + engine.ReasoningVersion, "part102": engine.USMCAVersion5 + "+" + engine.MissingFactVersion}[row.Route]
					if result.PromptVersion != wantVersion || result.ModeInput.Policy != "closed_nondecision_values_v1" || len(result.ModeInput.InputSHA) != 64 || len(result.ModeInput.OutputSHA) != 64 || result.LegalInput == nil {
						t.Fatal("specialist prompt/mode/legal-input provenance missing")
					}
					if mode == "stronger_minimization" && result.ModeInput.RemovedLines != 0 {
						t.Fatal("frozen specialist contact format is outside the removable-field grammar")
					}
					var wire map[string]any
					if json.Unmarshal([]byte((*m.captureForTest)[0].RequestBody), &wire) != nil {
						t.Fatal("SDK input invalid")
					}
					if mode == "original" {
						originalLegal = result.LegalInput
						originalSchema = wire["response_format"]
						originalMax = wire["max_tokens"]
					} else if !reflect.DeepEqual(originalLegal, result.LegalInput) || !reflect.DeepEqual(originalSchema, wire["response_format"]) || originalMax != wire["max_tokens"] {
						t.Fatal("date/exclusions/Japan/schema/quality settings drifted across modes")
					}
					seen[row.Route]++
				})
			}
		})
	}
	for _, route := range []string{"japan", "pharma", "textile", "part102"} {
		if seen[route] != 9 {
			t.Fatalf("fixed three-mode inventory incomplete: %s %d", route, seen[route])
		}
	}
}

func TestPrivacySupplementalUnknownRouteNeverFallsThroughToGeneral(t *testing.T) {
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unknown route sent HTTP") })
	_, err := runStudySupplementalCell(t, studySupplemental{ID: "unknown", Route: "invented"}, "automatic_tokenization", 0, m)
	if err == nil {
		t.Fatal("unsupported route pretended to be a general answered cell")
	}
}

func writeStudyGatewayText(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"model": "fixture-model", "choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": text}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 100, "total_tokens": 200}})
}
