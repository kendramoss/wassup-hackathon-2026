package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/corpus"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpengine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jurisdiction"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/router"
)

type studySupplemental struct {
	ID         string          `json:"id"`
	Route      string          `json:"route"`
	Endpoint   string          `json:"endpoint"`
	Input      json.RawMessage `json:"input"`
	SourcePath string          `json:"source_path"`
	SourceSHA  string          `json:"source_sha256"`
	Overlay    struct {
		KnownValues []string `json:"known_values"`
	} `json:"privacy_overlay"`
}
type studySupplementalResult struct {
	ID, Route, Mode, Outcome, PromptVersion string
	HTTPStatus                              int
	Prediction                              domain.Prediction
	API                                     map[string]any
	Stages                                  []string
	ModelMCP                                string
	TransportDifference                     string
	ModeInput                               studyModeReceipt `json:"mode_input"`
	LegalInput                              map[string]any   `json:"legal_input"`
	AdapterID                               string           `json:"adapter_id"`
	ContractSHA                             string           `json:"contract_sha256"`
	ApplicationLatencyMS                    int64            `json:"application_latency_ms"`
	RawAttemptLatencyMS                     int64            `json:"raw_attempt_latency_ms"`
}

func readStudySupplemental() ([]studySupplemental, error) {
	dir := "../../../eval/privacy/supplemental-v1"
	raw, e := os.ReadFile(filepath.Join(dir, "cases.jsonl"))
	if e != nil {
		return nil, errors.New("supplemental fixture unavailable")
	}
	manifestRaw, e := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if e != nil {
		return nil, errors.New("supplemental manifest unavailable")
	}
	var manifest struct {
		FixturesSHA string `json:"fixtures_sha256"`
		Count       int    `json:"selected_cases"`
		Status      string `json:"status"`
	}
	if json.Unmarshal(manifestRaw, &manifest) != nil {
		return nil, errors.New("supplemental manifest invalid")
	}
	h := sha256.Sum256(raw)
	if manifest.FixturesSHA != hex.EncodeToString(h[:]) || manifest.Count != 18 || manifest.Status != "frozen_before_scoring" {
		return nil, errors.New("supplemental immutable binding mismatch")
	}
	var rows []studySupplemental
	s := bufio.NewScanner(bytes.NewReader(raw))
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		var row studySupplemental
		if json.Unmarshal(s.Bytes(), &row) != nil || row.ID == "" {
			return nil, errors.New("supplemental row invalid")
		}
		rows = append(rows, row)
	}
	if s.Err() != nil || len(rows) != 18 {
		return nil, errors.New("supplemental inventory invalid")
	}
	return rows, nil
}

func validateStudySupplementalRow(row studySupplemental) error {
	rows, err := readStudySupplemental()
	if err != nil {
		return err
	}
	actual, err := json.Marshal(row)
	if err != nil {
		return errStudyWorkflow
	}
	for _, frozen := range rows {
		if frozen.ID == row.ID {
			expected, err := json.Marshal(frozen)
			if err == nil && bytes.Equal(actual, expected) {
				return nil
			}
			return errStudyWorkflow
		}
	}
	return errStudyWorkflow
}

type studySourceIndex struct {
	retr retrieval.Retriever
	err  error
}

var studyIndices = struct {
	sync.Mutex
	m map[string]studySourceIndex
}{m: map[string]studySourceIndex{}}

func studyListedRulings(pool interface {
	Get(string) (domain.Ruling, bool)
}, ids []string) ([]domain.Ruling, error) {
	var out []domain.Ruling
	for _, id := range ids {
		ruling, ok := pool.Get(id)
		if !ok {
			return nil, errStudyWorkflow
		}
		out = append(out, ruling)
	}
	return out, nil
}

func studyProductionIndex(route string) (retrieval.Retriever, error) {
	studyIndices.Lock()
	defer studyIndices.Unlock()
	if cached, ok := studyIndices.m[route]; ok {
		return cached.retr, cached.err
	}
	root := "../.."
	labelsName := "labels.jsonl"
	if route == "part102" {
		labelsName = "labels_usmca.jsonl"
	}
	labels, e := corpus.LoadLabels(filepath.Join(root, "data", labelsName))
	if e != nil {
		return nil, errors.New("public precedent labels unavailable")
	}
	pool, e := corpus.Load(labels, filepath.Join(root, "data/facts"))
	if e != nil {
		return nil, errors.New("public precedent facts unavailable")
	}
	rulings := pool.Rulings()
	if route == "textile" || route == "pharma" {
		name := "textile_rulings.json"
		if route == "pharma" {
			name = "pharma_rulings.json"
		}
		ids, e := corpus.LoadIDList(filepath.Join(root, "data", name))
		if e != nil {
			return nil, errors.New("specialist precedent list unavailable")
		}
		rulings, e = studyListedRulings(pool, ids)
		if e != nil {
			return nil, e
		}
		if route == "textile" {
			reasons, e := corpus.LoadReasoning(filepath.Join(root, "data/textile_reasoning.json"))
			if e != nil {
				return nil, errors.New("textile precedent reasoning unavailable")
			}
			rulings = corpus.WithReasoning(rulings, reasons)
		}
	}
	index := retrieval.NewBM25(rulings, engine.PrecedentText).WithRevision(corpus.RevisionOf(rulings))
	studyIndices.m[route] = studySourceIndex{retr: index}
	return index, nil
}

func studySpecialist(route string, model llm.Model, options engine.Options) (Predictor, error) {
	if route == "japan" {
		return jpengine.NewDefault(model, options.Model, jpengine.DefaultK)
	}
	index, e := studyProductionIndex(route)
	if e != nil {
		return nil, e
	}
	switch route {
	case "pharma":
		options.System, options.Version = engine.PharmaSystem, engine.PharmaVersion
		options = engine.WithMissingFactRule(options, true)
	case "textile":
		options.System, options.Version, options.PrecedentReasoning = engine.TextileSystem2, engine.TextileVersion2, true
	case "part102":
		o := engine.USMCAProduction()
		o.Model, o.K, o.MaxOutputTokens = options.Model, options.K, options.MaxOutputTokens
		options = engine.WithMissingFactRule(o, false)
	case "general":
	default:
		return nil, errors.New("unregistered specialist route")
	}
	return engine.New(model, index, options), nil
}

type studyCapturePredictor struct {
	inner  Predictor
	result *engine.Result
	input  *domain.Case
}

func studyLegalInput(c domain.Case) map[string]any {
	return map[string]any{"date": c.Date.Format(time.DateOnly), "exclude_rulings": append([]string(nil), c.Exclude...), "japan": c.Japan}
}
func studySupplementOutcome(p domain.Prediction) string {
	if p.Japan != nil {
		switch p.Japan.Outcome {
		case jpengine.Undetermined:
			return "abstained"
		case jpengine.Qualifies, jpengine.DoesNotQualify:
			return "answered"
		default:
			return "error"
		}
	}
	if strings.TrimSpace(p.Origin) == "" {
		return "abstained"
	}
	return "answered"
}

func (p studyCapturePredictor) Predict(ctx context.Context, c domain.Case) (engine.Result, error) {
	if p.input != nil {
		*p.input = c
		p.input.Exclude = append([]string(nil), c.Exclude...)
		if c.Japan != nil {
			j := *c.Japan
			p.input.Japan = &j
		}
	}
	r, e := p.inner.Predict(ctx, c)
	*p.result = r
	return r, e
}

func dispatchStudySupplementalCell(t *testing.T, row studySupplemental, mode string, repeat int, raw *studyGateway) (studySupplementalResult, error) {
	t.Helper()
	return dispatchStudySupplementalCellWith(t, row, mode, repeat, raw, nil)
}

// dispatchStudySupplementalCellProfile is the opt-in actual-profile entry
// point; the recording clients and options are not used.
func dispatchStudySupplementalCellProfile(t *testing.T, profile *studyRuntimeProfile, row studySupplemental, mode string, repeat int) (studySupplementalResult, error) {
	t.Helper()
	if profile == nil {
		return studySupplementalResult{}, errStudyGateway
	}
	return dispatchStudySupplementalCellWith(t, row, mode, repeat, nil, profile)
}

func studySupplementalFactory(raw *studyGateway, profile *studyRuntimeProfile, guard string) studyModelFactory {
	if profile != nil {
		return profile
	}
	return studyRecordingModels{raw: raw, guard: guard}
}

func dispatchStudySupplementalCellWith(t *testing.T, row studySupplemental, mode string, repeat int, raw *studyGateway, profile *studyRuntimeProfile) (studySupplementalResult, error) {
	t.Helper()
	if err := validateStudySupplementalRow(row); err != nil {
		return studySupplementalResult{ID: row.ID, Route: row.Route, Mode: mode, Outcome: "invalid_input"}, err
	}
	if mode != "original" && mode != "automatic_tokenization" && mode != "stronger_minimization" || repeat < 0 || repeat > 2 {
		return studySupplementalResult{}, errors.New("study condition invalid")
	}
	if row.Route != "japan" && row.Route != "pharma" && row.Route != "textile" && row.Route != "part102" {
		return runStudyWorkflowSupplementWith(t, row, mode, repeat, raw, profile)
	}
	var input struct {
		Date    string             `json:"date"`
		Facts   string             `json:"facts"`
		Exclude []string           `json:"exclude_rulings"`
		Japan   *domain.JapanInput `json:"japan"`
	}
	if json.Unmarshal(row.Input, &input) != nil {
		return studySupplementalResult{}, errors.New("supplemental prediction input invalid")
	}
	date, e := time.Parse("2006-01-02", input.Date)
	if e != nil {
		return studySupplementalResult{}, errors.New("supplemental date invalid")
	}
	facts, modeReceipt, e := studyModeFacts(mode, input.Facts)
	if e != nil {
		return studySupplementalResult{}, e
	}
	c := domain.Case{ID: row.ID, Date: date, Facts: facts, Exclude: input.Exclude, Japan: input.Japan}
	cell := row.ID + "/" + mode + "/" + strconv.Itoa(repeat)
	factory := studySupplementalFactory(raw, profile, "supplemental-recording")
	options := factory.settings().Engine
	result := studySupplementalResult{ID: row.ID, Route: row.Route, Mode: mode, Outcome: "error", ModeInput: modeReceipt}
	if e := factory.begin(cell, row.Route); e != nil {
		return result, e
	}
	if mode == "original" {
		model, e := factory.model(nil, cell, "engine", true)
		if e != nil {
			return result, e
		}
		predictor, e := studySpecialist(row.Route, model, options)
		if e != nil {
			return result, e
		}
		r, e := predictor.Predict(context.Background(), c)
		if e != nil {
			return result, e
		}
		result.Prediction = r.Prediction
		result.PromptVersion = r.Prediction.Trace.PromptVersion
		result.LegalInput = studyLegalInput(c)
		result.Outcome = studySupplementOutcome(result.Prediction)
		return result, nil
	}
	keys := apikey.New(apikey.NewMemory())
	key, _, e := keys.Issue(context.Background(), "supplemental-recording", 100)
	if e != nil {
		return result, e
	}
	var observed engine.Result
	var observedInput domain.Case
	regime := RegimeGeneral
	switch row.Route {
	case "pharma":
		regime = router.RegimePharma
	case "textile":
		regime = router.RegimeTextile
	case "part102":
		regime = router.RegimeUSMCA
	}
	hs := newHarnessWith(t, regime, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacyLease(t, d, factory.lease())
		d.Clarifier = nil
		guarded, e := factory.model(d.Privacy, cell, "engine", true)
		if e != nil {
			t.Fatal(e)
		}
		general, e := studySpecialist("general", guarded, options)
		if e != nil {
			t.Fatal(e)
		}
		d.Engine = general
		specialist, e := studySpecialist(row.Route, guarded, options)
		if e != nil {
			t.Fatal(e)
		}
		capture := studyCapturePredictor{inner: specialist, result: &observed, input: &observedInput}
		switch row.Route {
		case "pharma":
			d.Pharma = capture
		case "textile":
			d.Textile = capture
		case "part102":
			d.USMCA = capture
		case "japan":
			d.Jurisdictions = jurisdiction.Default()
			if e := d.Jurisdictions.Register(jurisdiction.Authority{Market: jurisdiction.JP, Agency: "Japan Customs", Rules: "Preferential origin", Precedents: "Japan Customs advance rulings", Engine: capture}); e != nil {
				t.Fatal(e)
			}
		}
	})
	input.Facts = facts
	body, _ := json.Marshal(input)
	status, api := hs.doAs(t, "POST", "/v1/cases/predict", string(body), map[string]string{"X-API-Key": key})
	result.HTTPStatus, result.API = status, api
	if status != 201 {
		return result, errors.New("supplemental protected prediction refused")
	}
	result.Prediction = observed.Prediction
	result.PromptVersion = observed.Prediction.Trace.PromptVersion
	result.LegalInput = studyLegalInput(observedInput)
	result.Outcome = studySupplementOutcome(result.Prediction)
	return result, nil
}
