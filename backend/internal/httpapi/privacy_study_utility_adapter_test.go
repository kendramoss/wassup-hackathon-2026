package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

type studyUtilityResult struct {
	engine.Result
	ModelAPI, ModelMCP, SavedCase string
}
type studyCellModel struct {
	inner llm.Model
	cell  string
}

func (m studyCellModel) Provider() string { return m.inner.Provider() }
func (m studyCellModel) Generate(ctx context.Context, r llm.Request) (llm.Response, error) {
	return m.inner.Generate(studyCellContext(ctx, m.cell), r)
}

type studyUtilityEngine struct {
	inner  *engine.Engine
	result *engine.Result
}

func (e studyUtilityEngine) Predict(ctx context.Context, c domain.Case) (engine.Result, error) {
	r, err := e.inner.Predict(ctx, c)
	*e.result = r
	return r, err
}

// Facts have already passed the driver's label-independent mode_input step.
// This runner cannot enable a real gateway; its gateway factory is loopback-only.
func runStudyUtilityCell(t *testing.T, mode string, repeat int, c domain.Case, raw *studyGateway, retr retrieval.Retriever, options engine.Options) (studyUtilityResult, error) {
	t.Helper()
	return runStudyUtilityCellWith(t, studyRecordingModels{raw: raw, guard: "utility-recording"}, mode, repeat, c, retr, options)
}

// runStudyUtilityCellProfile is the opt-in actual-profile entry point for
// future admitted execution; it takes every setting from the frozen profile.
func runStudyUtilityCellProfile(t *testing.T, profile *studyRuntimeProfile, mode string, repeat int, c domain.Case, retr retrieval.Retriever) (studyUtilityResult, error) {
	t.Helper()
	if profile == nil {
		return studyUtilityResult{}, errStudyGateway
	}
	return runStudyUtilityCellWith(t, profile, mode, repeat, c, retr, profile.settings().Engine)
}

func runStudyUtilityCellWith(t *testing.T, factory studyModelFactory, mode string, repeat int, c domain.Case, retr retrieval.Retriever, options engine.Options) (studyUtilityResult, error) {
	t.Helper()
	if (mode != "original" && mode != "automatic_tokenization" && mode != "stronger_minimization") || repeat < 0 || repeat > 2 {
		return studyUtilityResult{}, errors.New("unknown study mode or repeat")
	}
	cell := c.ID + "/" + mode + "/" + strconv.Itoa(repeat)
	if e := factory.begin(cell, "general"); e != nil {
		return studyUtilityResult{}, e
	}
	if mode == "original" {
		model, e := factory.model(nil, cell, "engine", true)
		if e != nil {
			return studyUtilityResult{}, e
		}
		r, e := engine.New(model, retr, options).Predict(context.Background(), c)
		return studyUtilityResult{Result: r}, e
	}
	keys := apikey.New(apikey.NewMemory())
	key, _, e := keys.Issue(context.Background(), "recording-study", 100)
	if e != nil {
		return studyUtilityResult{}, errors.New("study key creation failed")
	}
	var predicted engine.Result
	var cases store.Cases
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacyLease(t, d, factory.lease())
		cases = d.Cases
		model, e := factory.model(d.Privacy, cell, "engine", true)
		if e != nil {
			t.Fatal(e)
		}
		d.Engine = studyUtilityEngine{inner: engine.New(model, retr, options), result: &predicted}
	})
	body, e := json.Marshal(map[string]any{"facts": c.Facts, "date": c.Date.Format("2006-01-02"), "exclude_rulings": c.Exclude})
	if e != nil {
		return studyUtilityResult{}, errors.New("study input encoding failed")
	}
	status, api := hs.doAs(t, "POST", "/v1/cases/predict", string(body), map[string]string{"X-API-Key": key})
	if status != 201 {
		return studyUtilityResult{}, errors.New("protected study workflow refused")
	}
	id, _ := api["id"].(string)
	saved, e := cases.Get(context.Background(), id)
	if e != nil {
		return studyUtilityResult{}, errors.New("study saved state unavailable")
	}
	apiBytes, e := json.Marshal(api)
	if e != nil {
		return studyUtilityResult{}, errors.New("study model response encoding failed")
	}
	savedBytes, e := json.Marshal(saved)
	if e != nil {
		return studyUtilityResult{}, errors.New("study saved response encoding failed")
	}
	client := mcpClient(t, hs, map[string]string{"X-API-Key": key})
	res, structured := callTool(t, client, "get_case", map[string]any{"case_id": id})
	if res.IsError {
		return studyUtilityResult{}, errors.New("study MCP view refused")
	}
	mcpBytes, e := json.Marshal(structured)
	if e != nil {
		return studyUtilityResult{}, errors.New("study MCP encoding failed")
	}
	return studyUtilityResult{Result: predicted, ModelAPI: string(apiBytes), SavedCase: string(savedBytes), ModelMCP: text(res) + "\n" + string(mcpBytes)}, nil
}

func studyUtilityRecordingReceipt(id, mode string, repeat int, result studyUtilityResult, attempts []studyWireAttempt) map[string]any {
	money := func(n int64) string { return fmt.Sprintf("%d.%09d", n/1_000_000_000, n%1_000_000_000) }
	ledger := make([]map[string]any, 0, len(attempts))
	var cost, latency int64
	answerID := ""
	for _, attempt := range attempts {
		cost += attempt.CostNanos
		latency += attempt.LatencyMS
		ledger = append(ledger, map[string]any{"attempt_id": attempt.ID, "status": attempt.Status, "cost_usd": json.Number(money(attempt.CostNanos))})
		if attempt.Status == "answered" {
			answerID = attempt.ID
		}
	}
	p := result.Prediction
	return map[string]any{"case_id": id, "mode": mode, "repeat": repeat, "outcome": "answered", "origin": p.Origin,
		"confidence": p.Confidence, "in_scope": true, "regime": "general", "calibrated_confidence": p.CalibratedConfidence,
		"triage_route": actualStudyTriage(p, "general", true).Route, "triage_contract": studyTriageContract,
		"evidence_kind": "offline_fake_not_model_accuracy", "answer_attempt_id": answerID, "latency_ms": latency,
		"cost_usd": json.Number(money(cost)), "attempts": ledger}
}
