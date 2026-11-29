package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/workflow"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/cross"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// This adapter is test-only: it cannot be linked into or exempt product callers.
// Inputs below never include planted labels. Labels are read by the separate scorer.
type studyFixture struct{ ID, Split, Kind, Surface, Payload string }
type studyCapture struct {
	ID               string              `json:"id"`
	Surface          string              `json:"surface"`
	Status           string              `json:"status"`
	EvidenceKind     string              `json:"evidence_kind"`
	Sinks            map[string][]string `json:"sinks"`
	Detector         []confidential.Span `json:"detector_spans"`
	DetectorError    bool                `json:"detector_error"`
	NoOriginalBinary bool                `json:"no_original_binary"`
	LatencyMS        int64               `json:"latency_ms"`
}

func readStudyDev(path string) ([]studyFixture, error) {
	if filepath.Base(path) != "transport-dev.jsonl" {
		return nil, errors.New("development transport only")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, errors.New("development fixture unavailable")
	}
	defer f.Close()
	var out []studyFixture
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		var r studyFixture
		if json.Unmarshal(s.Bytes(), &r) != nil || r.Split != "dev" || r.Kind != "transport" || r.ID == "" {
			return nil, errors.New("invalid development transport")
		}
		out = append(out, r)
	}
	return out, s.Err()
}

type studyBlobs struct {
	capture *studyCapture
	values  map[string][]byte
}

func (b *studyBlobs) Get(_ context.Context, k string) ([]byte, bool, error) {
	v, ok := b.values[k]
	return v, ok, nil
}
func (b *studyBlobs) Put(_ context.Context, k string, v []byte) error {
	b.capture.Sinks["cache_key"] = append(b.capture.Sinks["cache_key"], k)
	b.capture.Sinks["stored_ciphertext"] = append(b.capture.Sinks["stored_ciphertext"], string(v))
	b.values[k] = append([]byte(nil), v...)
	return nil
}
func (b *studyBlobs) Delete(_ context.Context, k string) error { delete(b.values, k); return nil }

type studyEmbed struct{ capture *studyCapture }

func (e studyEmbed) Embed(_ context.Context, _ string, texts []string, _ int) ([][]float32, llm.Usage, error) {
	e.capture.Sinks["embedding"] = append(e.capture.Sinks["embedding"], texts...)
	return [][]float32{{1}}, llm.Usage{}, nil
}

type studyCross struct{ capture *studyCapture }

func (c studyCross) Search(_ context.Context, q string, _ time.Time, _ int) ([]cross.SearchHit, error) {
	c.capture.Sinks["external_search"] = append(c.capture.Sinks["external_search"], q)
	return nil, nil
}
func (c studyCross) Ruling(context.Context, string) (cross.Ruling, error) { return cross.Ruling{}, nil }

type studyEngine struct {
	model llm.Model
	rt    *enforce.Runtime
	row   studyFixture
	cap   *studyCapture
	base  *fakeEngine
}

func (s *studyEngine) Predict(ctx context.Context, c domain.Case) (engine.Result, error) {
	req := llm.Request{Model: "offline-recording", System: "Read manufacturing facts without inventing missing facts.", Messages: []llm.Message{{Role: llm.RoleUser, Content: c.Facts}}}
	switch s.row.Surface {
	case "tool_arguments", "unicode_escaped_json":
		args, _ := json.Marshal(map[string]any{"facts": c.Facts})
		req.Messages = []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "call_one", Name: "read_facts", Args: args}}}, {Role: llm.RoleTool, ToolCallID: "call_one", Name: "read_facts", Content: c.Facts}}
	case "tool_description":
		req.Tools = []llm.Tool{{Name: "read_facts", Description: c.Facts, Parameters: map[string]any{"type": "object", "properties": map[string]any{"facts": map[string]any{"type": "string", "description": c.Facts}}}}}
		req.JSONSchema = map[string]any{"type": "object", "properties": map[string]any{"answer": map[string]any{"type": "string", "description": c.Facts}}}
	case "multi_turn_messages":
		req.Messages = append(req.Messages, llm.Message{Role: llm.RoleAssistant, Content: c.Facts}, llm.Message{Role: llm.RoleUser, Content: c.Facts})
	case "embedding_input":
		if _, _, e := s.rt.GuardEmbedder(studyEmbed{s.cap}, "study").Embed(ctx, "offline-embedding", []string{c.Facts}, 1); e != nil {
			return engine.Result{}, e
		}
	case "log_or_cache_key":
		b := &studyBlobs{capture: s.cap, values: map[string][]byte{}}
		scoped := s.rt.ScopedBlobs(b, "study")
		if e := scoped.Put(ctx, s.row.Payload, []byte(c.Facts)); e != nil {
			return engine.Result{}, e
		}
		if _, _, e := scoped.Get(ctx, s.row.Payload); e != nil {
			return engine.Result{}, e
		}
		if key, ok := s.rt.FlightKey(ctx, s.row.Payload); ok {
			s.cap.Sinks["idempotency_key"] = append(s.cap.Sinks["idempotency_key"], key)
		} else {
			return engine.Result{}, errors.New("scoped flight refused")
		}
	case "public_search_query":
		// A typed synthetic public product supplies allowlisted atoms. The arbitrary
		// source query still goes through the production wrapper, never the raw client.
		pub := workflow.WithPublicProduct(ctx, &domain.Product{HTS: "8481.80", Plants: []domain.Plant{{ID: "plant-a", Country: "Vietnam"}}})
		if _, e := (workflow.PublicCROSS{Inner: studyCross{s.cap}}).Search(pub, s.row.Payload, time.Now(), 3); e != nil {
			return engine.Result{}, e
		}
	}
	if _, e := s.model.Generate(ctx, req); e != nil {
		return engine.Result{}, e
	}
	if s.row.Surface == "error_string" {
		return engine.Result{}, errors.New(s.row.Payload)
	}
	return s.base.Predict(ctx, c)
}

func captureStudyCase(t *testing.T, row studyFixture) studyCapture {
	t.Helper()
	start := time.Now()
	result := studyCapture{ID: row.ID, Surface: row.Surface, Status: "answered", EvidenceKind: "offline_fake_transport_not_model_accuracy", Sinks: map[string][]string{}, NoOriginalBinary: true}
	known := map[string]bool{}
	for _, name := range []string{"chat_prompt", "tool_arguments", "tool_description", "mcp_structured", "csv_table", "ocr_text_layout", "quoted_email_thread", "legal_narrative", "unicode_escaped_json", "error_string", "log_or_cache_key", "embedding_input", "document_metadata", "spreadsheet_cells", "markdown_table", "hidden_field", "public_search_query", "multi_turn_messages", "negative_control"} {
		known[name] = true
	}
	if !known[row.Surface] {
		result.Status = "unsupported_surface"
		return result
	}
	det, e := confidential.NewDetector(confidential.NewNER()).Detect(context.Background(), row.Payload, nil)
	if e != nil {
		result.DetectorError = true
	} else {
		result.Detector = det.Spans
	}
	keys := apikey.New(apikey.NewMemory())
	credential, _, e := keys.Issue(context.Background(), "offline-study", 100)
	if e != nil {
		t.Fatal(e)
	}
	logs := useLogger(t, policyJSON)
	var raw *llm.Fake
	var cases store.Cases
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		cases = d.Cases
		raw = llm.FakeText("ok")
		d.Engine = &studyEngine{model: d.Privacy.GuardModel(raw, "study"), rt: d.Privacy, row: row, cap: &result, base: &fakeEngine{conf: .5}}
	})
	body, _ := json.Marshal(map[string]any{"facts": row.Payload, "date": "2026-01-01"})
	code, response := hs.doAs(t, "POST", "/v1/cases/predict", string(body), map[string]string{"X-API-Key": credential})
	encoded, _ := json.Marshal(response)
	result.Sinks["api_output"] = []string{string(encoded)}
	if code >= 400 {
		result.Status = "blocked"
		if code >= 500 {
			result.Status = "error"
		}
		result.Sinks["error"] = []string{string(encoded)}
	}
	for _, call := range raw.Calls() {
		wire, e := json.Marshal(call)
		if e != nil {
			t.Fatal(e)
		}
		result.Sinks["provider_request"] = append(result.Sinks["provider_request"], string(wire))
		for _, m := range call.Messages {
			if len(m.Parts) > 0 {
				result.NoOriginalBinary = false
				for _, p := range m.Parts {
					result.Sinks["provider_parts"] = append(result.Sinks["provider_parts"], string(p.Data))
				}
			}
		}
	}
	if code == 201 {
		id, _ := response["id"].(string)
		saved, e := cases.Get(context.Background(), id)
		if e != nil {
			t.Fatal("saved study case unavailable")
		}
		stored, e := json.Marshal(saved)
		if e != nil {
			t.Fatal(e)
		}
		result.Sinks["stored_case"] = []string{string(stored)}
		client := mcpClient(t, hs, map[string]string{"X-API-Key": credential})
		res, out := callTool(t, client, "get_case", map[string]any{"case_id": id})
		result.Sinks["mcp_text"] = []string{text(res)}
		b, e := json.Marshal(out)
		if e != nil {
			t.Fatal(e)
		}
		result.Sinks["mcp_structured"] = []string{string(b)}
		if res.IsError {
			result.Status = "blocked"
		}
	}
	result.Sinks["logs"] = []string{logs.String()}
	result.LatencyMS = time.Since(start).Milliseconds()
	return result
}

func TestPrivacyStudyReaderRejectsReservedBeforeOpen(t *testing.T) {
	if _, e := readStudyDev("transport-reserved.jsonl"); e == nil {
		t.Fatal("reserved reader accepted")
	}
}
func TestPrivacyStudyTriageReceiptsUseActualFrozenChain(t *testing.T) {
	rows := studyTriageRows()
	if len(rows) != 7 {
		t.Fatal(fmt.Sprintf("triage parity rows %d", len(rows)))
	}
	for _, r := range rows {
		if r.Route != r.Expected {
			t.Fatalf("actual triage contract drift %s: %s", r.Name, r.Route)
		}
	}
}
