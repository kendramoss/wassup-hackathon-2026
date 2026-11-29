package httpapi

import (
	"encoding/json"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpengine"
	"net/http"
	"strings"
	"testing"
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
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if row.Route == "japan" {
					writeStudyGatewayText(w, `{"outcome":"undetermined","criterion":"NONE","origin_country":"","deciding_rule":"Recorded rule context","confidence":0.5,"reasoning":"Offline compatibility response; materials need confirmation.","cited_rulings":[]}`)
					return
				}
				answerGateway(w)
			})
			m.cfg.MaxCellAttempts = 8
			m.cfg.MaxOutputTokens = 8192
			result, err := runStudySupplementalCell(t, row, "automatic_tokenization", 0, m)
			if err != nil {
				t.Fatal(err)
			}
			if result.HTTPStatus != 201 || result.Outcome != "answered" || len(*m.captureForTest) == 0 {
				t.Fatalf("route not actually executed: %+v", result)
			}
			all := ""
			for _, a := range *m.captureForTest {
				all += a.RequestBody
			}
			if strings.Contains(all, "Zevral") || strings.Contains(all, "Quencrest") || strings.Contains(all, "route@suppl.example.com") {
				t.Fatal("supplemental party escaped actual SDK body")
			}
			wantVersion := map[string]string{"japan": jpengine.PromptVersion, "pharma": engine.PharmaVersion + "+" + engine.MissingFactVersion + "+one-country", "textile": engine.TextileVersion2 + "+" + engine.ReasoningVersion, "part102": engine.USMCAVersion5 + "+" + engine.MissingFactVersion}[row.Route]
			if result.PromptVersion != wantVersion {
				t.Fatalf("wrong specialist prompt: got %q want %q", result.PromptVersion, wantVersion)
			}
			seen[row.Route]++
		})
	}
	for _, route := range []string{"japan", "pharma", "textile", "part102"} {
		if seen[route] != 3 {
			t.Fatalf("incomplete fixed specialist inventory %s:%d", route, seen[route])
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
