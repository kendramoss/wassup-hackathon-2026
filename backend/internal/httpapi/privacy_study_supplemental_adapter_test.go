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

type studySourceIndex struct {
	retr retrieval.Retriever
	err  error
}

var studyIndices = struct {
	sync.Mutex
	m map[string]studySourceIndex
}{m: map[string]studySourceIndex{}}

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
		rulings = nil
		for _, id := range ids {
			if r, ok := pool.Get(id); ok {
				rulings = append(rulings, r)
			}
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
}

func (p studyCapturePredictor) Predict(ctx context.Context, c domain.Case) (engine.Result, error) {
	r, e := p.inner.Predict(ctx, c)
	*p.result = r
	return r, e
}

func runStudySupplementalCell(t *testing.T, row studySupplemental, mode string, repeat int, raw *studyGateway) (studySupplementalResult, error) {
	t.Helper()
	if mode != "original" && mode != "automatic_tokenization" && mode != "stronger_minimization" || repeat < 0 || repeat > 2 {
		return studySupplementalResult{}, errors.New("study condition invalid")
	}
	if row.Route != "japan" && row.Route != "pharma" && row.Route != "textile" && row.Route != "part102" {
		return runStudyWorkflowSupplement(t, row, mode, repeat, raw)
	}
	var input struct {
		Date, Facts string
		Exclude     []string           `json:"exclude_rulings"`
		Japan       *domain.JapanInput `json:"japan"`
	}
	if json.Unmarshal(row.Input, &input) != nil {
		return studySupplementalResult{}, errors.New("supplemental prediction input invalid")
	}
	date, e := time.Parse("2006-01-02", input.Date)
	if e != nil {
		return studySupplementalResult{}, errors.New("supplemental date invalid")
	}
	c := domain.Case{ID: row.ID, Date: date, Facts: input.Facts, Exclude: input.Exclude, Japan: input.Japan}
	model := studyCellModel{inner: raw, cell: row.ID + "/" + mode + "/" + strconv.Itoa(repeat)}
	options := engine.Options{Model: raw.cfg.Model, K: 5, MaxOutputTokens: 512}
	result := studySupplementalResult{ID: row.ID, Route: row.Route, Mode: mode, Outcome: "error"}
	if mode == "original" {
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
		result.Outcome = "answered"
		return result, nil
	}
	keys := apikey.New(apikey.NewMemory())
	key, _, e := keys.Issue(context.Background(), "supplemental-recording", 100)
	if e != nil {
		return result, e
	}
	var observed engine.Result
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
		enableWorkflowPrivacy(t, d)
		d.Clarifier = nil
		guarded := d.Privacy.GuardModel(model, "supplemental-recording")
		general, e := studySpecialist("general", guarded, options)
		if e != nil {
			t.Fatal(e)
		}
		d.Engine = general
		specialist, e := studySpecialist(row.Route, guarded, options)
		if e != nil {
			t.Fatal(e)
		}
		capture := studyCapturePredictor{inner: specialist, result: &observed}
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
	status, api := hs.doAs(t, "POST", "/v1/cases/predict", string(row.Input), map[string]string{"X-API-Key": key})
	result.HTTPStatus, result.API = status, api
	if status != 201 {
		return result, errors.New("supplemental protected prediction refused")
	}
	result.Prediction = observed.Prediction
	result.PromptVersion = observed.Prediction.Trace.PromptVersion
	result.Outcome = "answered"
	return result, nil
}
