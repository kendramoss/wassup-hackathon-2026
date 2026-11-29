package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

type studyNativePreparation struct {
	prepared media.Prepared
	err      error
}

var studyNativeCache = struct {
	sync.Mutex
	entries map[string]studyNativePreparation
}{entries: map[string]studyNativePreparation{}}

type studyNativePreparer struct {
	sha      string
	prepared media.Prepared
}

func (p studyNativePreparer) Prepare(_ context.Context, files []media.Input) (media.Prepared, error) {
	if len(files) != 1 {
		return media.Prepared{}, errStudyWorkflow
	}
	sum := sha256.Sum256(files[0].Data)
	if hex.EncodeToString(sum[:]) != p.sha {
		return media.Prepared{}, errStudyWorkflow
	}
	out := p.prepared
	out.Pages = append([]media.PageStats(nil), out.Pages...)
	out.Unreadable = append([]media.Unreadable(nil), out.Unreadable...)
	return out, nil
}
func nativeStudyPreparation(t *testing.T, row studySupplemental) ([]byte, media.Info, media.Prepared, error) {
	t.Helper()
	switch row.SourcePath {
	case "backend/internal/media/testdata/bom150.png", "backend/internal/media/testdata/bom150.webp", "backend/internal/media/testdata/bom150-rot90.webp":
	default:
		return nil, media.Info{}, media.Prepared{}, errStudyWorkflow
	}
	original, err := os.ReadFile(filepath.Join("../../..", row.SourcePath))
	if err != nil {
		return nil, media.Info{}, media.Prepared{}, errStudyWorkflow
	}
	sum := sha256.Sum256(original)
	if hex.EncodeToString(sum[:]) != row.SourceSHA {
		return nil, media.Info{}, media.Prepared{}, errStudyWorkflow
	}
	info, err := media.Check(original)
	if err != nil {
		return nil, media.Info{}, media.Prepared{}, err
	}
	studyNativeCache.Lock()
	defer studyNativeCache.Unlock()
	entry, ok := studyNativeCache.entries[row.SourceSHA]
	if !ok {
		ocr, err := media.NewOCR(media.Config{TempDir: t.TempDir()})
		entry.err = err
		if err == nil {
			entry.prepared, entry.err = ocr.Prepare(context.Background(), []media.Input{{Info: info, Data: original}})
		}
		if entry.err == nil {
			studyNativeCache.entries[row.SourceSHA] = entry
		}
	}
	prepared := entry.prepared
	prepared.Pages = append([]media.PageStats(nil), prepared.Pages...)
	prepared.Unreadable = append([]media.Unreadable(nil), prepared.Unreadable...)
	return original, info, prepared, entry.err
}

func runStudyMediaSupplement(t *testing.T, row studySupplemental, mode string, repeat int, raw *studyGateway) (studySupplementalResult, error) {
	t.Helper()
	return runStudyMediaSupplementWith(t, row, mode, repeat, raw, nil)
}

func runStudyMediaSupplementWith(t *testing.T, row studySupplemental, mode string, repeat int, raw *studyGateway, profile *studyRuntimeProfile) (studySupplementalResult, error) {
	t.Helper()
	result := studySupplementalResult{ID: row.ID, Route: row.Route, Mode: mode, Outcome: "error", API: map[string]any{}}
	original, info, prepared, err := nativeStudyPreparation(t, row)
	if err != nil {
		var preparationError *media.PrepareError
		if errors.As(err, &preparationError) {
			result.HTTPStatus = preparationError.PublicStatus()
			result.Outcome = "blocked_unreadable"
			if preparationError.Code == media.CodeUnavailable {
				result.Outcome = "blocked_unavailable"
			}
			result.API["error_code"] = preparationError.PublicCode()
		}
		return result, errStudyWorkflow
	}
	sum := sha256.Sum256([]byte(prepared.Text))
	result.API["native_text_sha256"] = hex.EncodeToString(sum[:])
	result.API["native_pages"] = prepared.Pages
	result.API["native_engine"] = prepared.Engine
	result.Stages = append(result.Stages, "actual-native-ocr")
	facts, modeReceipt, err := studyModeFacts(mode, sourceMediaFacts(prepared))
	if err != nil {
		return result, err
	}
	result.ModeInput = modeReceipt
	modeText, _, err := studyModeFacts(mode, prepared.Text)
	if err != nil {
		return result, err
	}
	if mode == "stronger_minimization" && strings.HasSuffix(prepared.Text, "\n") {
		modeText += "\n"
	}
	prepared.Text = modeText
	facts = strings.TrimSpace(facts)
	if strings.TrimSpace(sourceMediaFacts(prepared)) != facts {
		return result, errStudyWorkflow
	}
	cell := row.ID + "/" + mode + "/" + strconv.Itoa(repeat)
	factory := studySupplementalFactory(raw, profile, "native-study-recording")
	if err := factory.begin(cell, row.Route); err != nil {
		return result, err
	}
	index, err := studyProductionIndex("general")
	if err != nil {
		return result, err
	}
	settings := factory.settings()
	options := settings.Engine
	build := func(rt *enforce.Runtime, role string, engineRole bool) llm.Model {
		m, e := factory.model(rt, cell, role, engineRole)
		if e != nil {
			t.Fatal(e)
		}
		return m
	}
	const date = "2026-11-28"
	if mode == "original" {
		// All modes consume this exact bound native text, never original pixels.
		draft, err := extract.New(build(nil, "extract", false), settings.ExtractModel).Extract(context.Background(), facts, "", nil)
		if err != nil {
			return result, errStudyWorkflow
		}
		result.API["draft"] = draft
		result.Stages = append(result.Stages, "actual-extract-core")
		day, _ := time.Parse(time.DateOnly, date)
		prediction, err := engine.New(build(nil, "engine", true), index, options).Predict(context.Background(), domain.Case{ID: row.ID, Date: day, Facts: facts})
		if err != nil {
			return result, errStudyWorkflow
		}
		result.Prediction = prediction.Prediction
		result.PromptVersion = prediction.Prediction.Trace.PromptVersion
		result.API["prediction"] = prediction.Prediction
		result.TransportDifference = "original semantic-core native-text baseline; protected authenticated source/MCP transport; full transport latency is not causally paired"
		result.Stages = append(result.Stages, "actual-predict-core")
		result.Outcome = studySupplementOutcome(result.Prediction)
		return result, nil
	}
	keys := apikey.New(apikey.NewMemory())
	key, _, err := keys.Issue(context.Background(), "native-study-recording", 1000)
	if err != nil {
		return result, errStudyWorkflow
	}
	var observed engine.Result
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		d.Clarifier = nil
		enableWorkflowPrivacyLease(t, d, factory.lease())
		d.Engine = studyCapturePredictor{inner: engine.New(build(d.Privacy, "engine", true), index, options), result: &observed}
		d.Extractor = extract.New(build(d.Privacy, "extract", false), settings.ExtractModel)
		d.MediaExtractor = extract.New(build(d.Privacy, "extract", false), settings.ExtractModel).WithPreparer(studyNativePreparer{sha: row.SourceSHA, prepared: prepared})
	})
	headers := map[string]string{"X-API-Key": key}
	body, contentType := mediaBody(t, []upload{{"uploaded-source" + filepath.Ext(row.SourcePath), info.MIMEType, original}}, nil)
	request := httptest.NewRequest(http.MethodPost, "/v1/sources", bytes.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("X-API-Key", key)
	response := httptest.NewRecorder()
	hs.h.ServeHTTP(response, request)
	result.HTTPStatus = response.Code
	var uploaded map[string]any
	if json.Unmarshal(response.Body.Bytes(), &uploaded) != nil || response.Code != 201 {
		return result, errStudyWorkflow
	}
	sourceID, ok := uploaded["source_id"].(string)
	if !ok || len(sourceID) != 44 {
		return result, errStudyWorkflow
	}
	result.Stages = append(result.Stages, "authenticated-native-source-upload")
	client := mcpClient(t, hs, headers)
	extracted, draft := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": sourceID})
	result.ModelMCP += text(extracted) + "\n" + stringMustJSON(draft)
	if extracted.IsError {
		return result, errStudyWorkflow
	}
	result.API["draft"] = draft
	result.Stages = append(result.Stages, "actual-source-extraction")
	predicted, out := callTool(t, client, "predict_origin", map[string]any{"source_id": sourceID, "date": date})
	result.ModelMCP += text(predicted) + "\n" + stringMustJSON(out)
	if predicted.IsError {
		return result, errStudyWorkflow
	}
	result.Prediction = observed.Prediction
	result.PromptVersion = observed.Prediction.Trace.PromptVersion
	result.API["prediction"] = out
	result.Stages = append(result.Stages, "actual-source-predict")
	result.Outcome = studySupplementOutcome(result.Prediction)
	return result, nil
}
