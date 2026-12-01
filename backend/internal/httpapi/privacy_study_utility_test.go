package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
)

type utilityRecordingRetriever struct {
	rulings []domain.Ruling
	seen    []string
}

func (r *utilityRecordingRetriever) Search(_ context.Context, _ string, _ int, allow func(domain.Ruling) bool) ([]retrieval.Hit, error) {
	var out []retrieval.Hit
	for _, x := range r.rulings {
		if allow(x) {
			r.seen = append(r.seen, x.ID)
			out = append(out, retrieval.Hit{Ruling: x, Score: 1})
		}
	}
	return out, nil
}

func TestPrivacyUtilityActualEngineAndWorkflowUseIdenticalLegalOptions(t *testing.T) {
	for _, mode := range []string{"original", "automatic_tokenization", "stronger_minimization"} {
		t.Run(mode, func(t *testing.T) {
			var wireBody string
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				var request map[string]any
				if e := json.NewDecoder(r.Body).Decode(&request); e != nil {
					t.Error(e)
				}
				b, _ := json.Marshal(request)
				wireBody = string(b)
				answerGateway(w)
			})
			d := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
			retr := &utilityRecordingRetriever{rulings: []domain.Ruling{
				{ID: "H000001", Date: d.Add(-24 * time.Hour), Facts: "Earlier public assembly facts.", Origin: "Mexico", Holding: "Public precedent holding."},
				{ID: "H000002", Date: d.Add(24 * time.Hour), Facts: "FUTURE_CANARY_NOT_ALLOWED", Origin: "Thailand"},
				{ID: "H000003", Date: d.Add(-24 * time.Hour), Facts: "OWN_CANARY_NOT_ALLOWED", Origin: "China"},
			}}
			c := domain.Case{ID: "H000003", Date: d, Facts: "Supplier: Cedar Arc Industries\nMotor assembly takes place in Mexico.", Exclude: []string{"H000003"}}
			options := engine.Options{Model: "fixture-model", K: 5, MaxOutputTokens: 512}
			result, e := runStudyUtilityCell(t, mode, 0, c, m, retr, options)
			if e != nil {
				t.Fatal(e)
			}
			if result.Prediction.Origin != "Mexico" || len(*m.captureForTest) != 1 {
				t.Fatalf("actual legal engine failed: %+v", result)
			}
			if strings.Contains(wireBody, "FUTURE_CANARY") || strings.Contains(wireBody, "OWN_CANARY") || len(retr.seen) != 1 || retr.seen[0] != "H000001" {
				t.Fatalf("precedent date/self exclusion failed: %v", retr.seen)
			}
			if !strings.Contains(wireBody, "Earlier public assembly facts") || !strings.Contains(wireBody, "Mexico") {
				t.Fatal("real precedent/legal facts missing")
			}
			if mode == "original" && !strings.Contains(wireBody, "Cedar Arc") {
				t.Fatal("public/synthetic raw reference was silently projected")
			}
			if mode != "original" {
				if strings.Contains(wireBody, "Cedar Arc") || strings.Contains(result.ModelAPI, "Cedar Arc") || strings.Contains(result.ModelMCP, "Cedar Arc") {
					t.Fatal("protected utility path exposed supplier")
				}
				if result.SavedCase == "" || result.ModelMCP == "" {
					t.Fatal("protected utility skipped actual saved-case/MCP boundaries")
				}
			}
			if actualStudyTriage(result.Prediction, "general", true).Route == "auto" {
				t.Fatal("fixed triage did not use model confidence")
			}
		})
	}
}

func TestPrivacyUtilityUnknownModeRefusesBeforeWire(t *testing.T) {
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unknown mode reached wire") })
	_, e := runStudyUtilityCell(t, "unprotected", 0, domain.Case{}, m, nil, engine.Options{})
	if e == nil {
		t.Fatal("unknown study mode admitted")
	}
}
