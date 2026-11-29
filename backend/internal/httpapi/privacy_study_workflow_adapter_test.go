package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/caseagent"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/corpus"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/nearmiss"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/verifier"
)

var errStudyWorkflow = errors.New("supplemental workflow refused or failed")

type studyExcludedRetriever struct {
	inner   retrieval.Retriever
	exclude map[string]bool
}

func (s studyExcludedRetriever) Search(ctx context.Context, query string, k int, allow func(domain.Ruling) bool) ([]retrieval.Hit, error) {
	return s.inner.Search(ctx, query, k, func(r domain.Ruling) bool { return !s.exclude[r.ID] && (allow == nil || allow(r)) })
}

type studyExcludedSearcher struct {
	inner   verifier.Searcher
	exclude map[string]bool
}

func (s studyExcludedSearcher) Search(ctx context.Context, q string, before time.Time, exclude map[string]bool) ([]verifier.Hit, error) {
	return s.inner.Search(ctx, q, before, s.union(exclude))
}
func (s studyExcludedSearcher) Read(ctx context.Context, id string, before time.Time, exclude map[string]bool) (string, error) {
	return s.inner.Read(ctx, id, before, s.union(exclude))
}
func (s studyExcludedSearcher) union(exclude map[string]bool) map[string]bool {
	out := map[string]bool{}
	for id, value := range exclude {
		out[id] = value
	}
	for id, value := range s.exclude {
		out[id] = value
	}
	return out
}

func studySupplementSource(row studySupplemental) ([]byte, error) {
	if row.SourcePath != "backend/testdata/heatgun_2022.json" {
		return nil, errStudyWorkflow
	}
	raw, err := os.ReadFile(filepath.Join("../../..", row.SourcePath))
	if err != nil {
		return nil, errStudyWorkflow
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != row.SourceSHA {
		return nil, errStudyWorkflow
	}
	return raw, nil
}

func runStudyWorkflowSupplement(t *testing.T, row studySupplemental, mode string, repeat int, raw *studyGateway) (studySupplementalResult, error) {
	t.Helper()
	return runStudyWorkflowSupplementWith(t, row, mode, repeat, raw, nil)
}

func runStudyWorkflowSupplementWith(t *testing.T, row studySupplemental, mode string, repeat int, raw *studyGateway, profile *studyRuntimeProfile) (studySupplementalResult, error) {
	t.Helper()
	result := studySupplementalResult{ID: row.ID, Route: row.Route, Mode: mode, Outcome: "error", API: map[string]any{}}
	if row.Route == "media" {
		return runStudyMediaSupplementWith(t, row, mode, repeat, raw, profile)
	}
	if row.Route != "planner" && row.Route != "chat" && row.Route != "mcp-source" {
		result.Outcome = "unsupported"
		return result, errStudyWorkflow
	}
	source, err := studySupplementSource(row)
	if err != nil {
		return result, err
	}
	var fixture map[string]json.RawMessage
	if json.Unmarshal(source, &fixture) != nil {
		return result, errStudyWorkflow
	}
	input := map[string]any{}
	for _, key := range []string{"date", "product", "family", "exclude_rulings", "current_origin"} {
		if value, ok := fixture[key]; ok {
			var v any
			if json.Unmarshal(value, &v) != nil {
				return result, errStudyWorkflow
			}
			input[key] = v
		}
	}
	if len(row.Overlay.KnownValues) != 2 {
		return result, errStudyWorkflow
	}
	var product domain.Product
	productJSON, _ := json.Marshal(input["product"])
	if json.Unmarshal(productJSON, &product) != nil {
		return result, errStudyWorkflow
	}
	templates, err := planner.LoadTemplates()
	if err != nil {
		return result, errStudyWorkflow
	}
	family, _ := input["family"].(string)
	template, ok := templates[family]
	if !ok {
		return result, errStudyWorkflow
	}
	// Preserve the exact production-rendered manufacturing facts before adding
	// a fixed nondecision contact field; no expected-answer label is input.
	facts := planner.Render(product, template) + "\nContact: " + row.Overlay.KnownValues[0] + " <" + row.Overlay.KnownValues[1] + ">"
	facts, modeReceipt, err := studyModeFacts(mode, facts)
	if err != nil {
		return result, err
	}
	result.ModeInput = modeReceipt
	input["facts"] = facts
	exclude := map[string]bool{}
	if ids, ok := input["exclude_rulings"].([]any); ok {
		for _, value := range ids {
			if id, ok := value.(string); ok {
				exclude[id] = true
			}
		}
	}
	if current, ok := input["current_origin"].(map[string]any); ok {
		if id, ok := current["ruling"].(string); ok {
			exclude[id] = true
		}
	}
	index, err := studyProductionIndex("general")
	if err != nil {
		return result, err
	}
	labels, err := corpus.LoadLabels("../../data/labels.jsonl")
	if err != nil {
		return result, errStudyWorkflow
	}
	pool, err := corpus.Load(labels, "../../data/facts")
	if err != nil {
		return result, errStudyWorkflow
	}
	local, err := verifier.NewLocal(labels, "../../data/facts", "../../data/raw")
	if err != nil {
		return result, errStudyWorkflow
	}
	searcher := studyExcludedSearcher{inner: local, exclude: exclude}
	keys := apikey.New(apikey.NewMemory())
	key, _, err := keys.Issue(context.Background(), "workflow-recording", 1000)
	if err != nil {
		return result, errStudyWorkflow
	}
	cell := row.ID + "/" + mode + "/" + strconv.Itoa(repeat)
	factory := studySupplementalFactory(raw, profile, "workflow-recording")
	if err := factory.begin(cell, row.Route); err != nil {
		return result, err
	}
	settings := factory.settings()
	var observed engine.Result
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		d.Clarifier = nil
		d.Precedents = pool
		var rt *enforce.Runtime
		if mode != "original" {
			enableWorkflowPrivacyLease(t, d, factory.lease())
			rt = d.Privacy
		}
		build := func(role string, engineRole bool) llm.Model {
			m, e := factory.model(rt, cell, role, engineRole)
			if e != nil {
				t.Fatal(e)
			}
			return m
		}
		actual := engine.New(build("engine", true), studyExcludedRetriever{inner: index, exclude: exclude}, settings.Engine)
		d.Engine = studyCapturePredictor{inner: actual, result: &observed}
		verify := build("verifier", false)
		check := verifier.NewMajority(verifier.NewWithPanel(verify, searcher, settings.Verifier, settings.Panel, settings.PanelLow, settings.PanelHigh), settings.Votes)
		planOptions := settings.Planner
		if settings.NearMiss {
			planOptions.NearMiss = nearmiss.New(build("near_miss", false), settings.NearMissModel, searcher, settings.NearMissTokens)
			if settings.Follow {
				planOptions.FollowAdvice, planOptions.Mapper = true, nearmiss.NewMapper(build("verifier", false), settings.MapperModel)
			}
		}
		d.Planner = planner.New(d.Templates, actual, check, planOptions)
		d.Agent = caseagent.New(build("agent", false), settings.AgentModel, searcher, NewCasePredictor(*d))
		d.Extractor = extract.New(build("extract", false), settings.ExtractModel)
	})
	headers := map[string]string{"X-API-Key": key}
	client := mcpClient(t, hs, headers)
	inputBody, _ := json.Marshal(input)
	var predicted map[string]any
	if mode == "original" {
		result.TransportDifference = "original semantic-core/REST baseline; protected authenticated source/MCP transport; full transport latency is not causally paired"
		status, out := hs.doAs(t, "POST", "/v1/cases/predict", string(inputBody), headers)
		result.HTTPStatus = status
		if status != 201 {
			return result, errStudyWorkflow
		}
		predicted = out
		result.Stages = append(result.Stages, "original-core-predict")
	} else {
		status, upload := hs.doAs(t, "POST", "/v1/sources", string(inputBody), headers)
		result.HTTPStatus = status
		if status != 201 {
			return result, errStudyWorkflow
		}
		sourceID, ok := upload["source_id"].(string)
		if !ok || len(sourceID) != 44 {
			return result, errStudyWorkflow
		}
		result.Stages = append(result.Stages, "authenticated-source-upload")
		tool, out := callTool(t, client, "predict_origin", map[string]any{"source_id": sourceID, "date": input["date"]})
		result.ModelMCP += text(tool) + "\n" + stringMustJSON(out)
		if tool.IsError {
			return result, errStudyWorkflow
		}
		predicted = out
		result.Stages = append(result.Stages, "mcp-source-predict")
	}
	id, _ := predicted["id"].(string)
	if id == "" {
		id, _ = predicted["case_id"].(string)
	}
	if id == "" {
		return result, errStudyWorkflow
	}
	result.Prediction = observed.Prediction
	result.PromptVersion = observed.Prediction.Trace.PromptVersion
	result.API["prediction"] = predicted
	tool, saved := callTool(t, client, "get_case", map[string]any{"case_id": id})
	result.ModelMCP += text(tool) + "\n" + stringMustJSON(saved)
	if tool.IsError {
		return result, errStudyWorkflow
	}
	result.Stages = append(result.Stages, "mcp-get-case")
	if row.Route == "planner" || row.Route == "mcp-source" {
		tool, planned := callTool(t, client, "plan_production_moves", map[string]any{"case_id": id, "target_country": "Thailand"})
		result.ModelMCP += text(tool) + "\n" + stringMustJSON(planned)
		if tool.IsError {
			return result, errStudyWorkflow
		}
		result.API["plan"] = planned
		result.Stages = append(result.Stages, "actual-planner-verifier")
	}
	if row.Route == "chat" || row.Route == "mcp-source" {
		status, reply := hs.doAs(t, "POST", "/v1/cases/"+id+"/ask", `{"question":"Which manufacturing facts are missing? Read this case before answering."}`, headers)
		result.HTTPStatus = status
		if status != 200 {
			return result, errStudyWorkflow
		}
		result.API["chat"] = reply
		result.Stages = append(result.Stages, "actual-agent-tools")
	}
	result.Outcome = studySupplementOutcome(result.Prediction)
	return result, nil
}
