package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jurisdiction"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

type importCapture struct {
	m    llm.Model
	base *fakeEngine
}

func (c *importCapture) Predict(ctx context.Context, in domain.Case) (engine.Result, error) {
	if _, err := c.m.Generate(ctx, llm.Request{Model: "fake", System: "Assess the manufacturing facts.", Messages: []llm.Message{{Role: llm.RoleUser, Content: stringMustJSON(in)}}}); err != nil {
		return engine.Result{}, err
	}
	return c.base.Predict(ctx, in)
}
func TestConcurrentMarketsImportOneSourceIntoDistinctGuardedTargets(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	secret, _, _ := keys.Issue(context.Background(), "concurrent source", 100)
	var raw *llm.Fake
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		raw = llm.FakeText("ok")
		capture := &importCapture{m: d.Privacy.GuardModel(raw, "import-capture"), base: &fakeEngine{conf: .97}}
		d.Engine = capture
		d.Jurisdictions, _ = jurisdiction.NewRegistry(jurisdiction.USAuthority, jurisdiction.Authority{Market: jurisdiction.CA, Agency: "test authority", Rules: "test rules", Precedents: "test public fixtures", Engine: capture})
	})
	code, source := hs.doAs(t, "POST", "/v1/sources", `{"facts":"Supplier: Wendell Quillfeather Industries. Cotton from Vietnam woven in Thailand."}`, map[string]string{"X-API-Key": secret})
	if code != 201 {
		t.Fatal(code, source)
	}
	type response struct {
		status int
		body   map[string]any
	}
	responses := make(chan response, 2)
	var wg sync.WaitGroup
	for _, market := range []string{"us", "ca"} {
		wg.Add(1)
		go func(market string) {
			defer wg.Done()
			body := `{"source_id":"` + source["source_id"].(string) + `","jurisdiction":"` + market + `","date":"2026-01-01"}`
			req := httptest.NewRequest("POST", "/v1/cases/predict", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-API-Key", secret)
			rec := httptest.NewRecorder()
			hs.h.ServeHTTP(rec, req)
			var out map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			responses <- response{rec.Code, out}
		}(market)
	}
	wg.Wait()
	close(responses)
	ids := map[string]bool{}
	for result := range responses {
		if result.status != 201 {
			t.Fatalf("concurrent market %d %v", result.status, result.body)
		}
		id, _ := result.body["id"].(string)
		if ids[id] || id == "" {
			t.Fatal("targets share an identity")
		}
		ids[id] = true
	}
	calls := raw.Calls()
	if len(calls) != 2 {
		t.Fatalf("actual guarded sends %d", len(calls))
	}
	var tokens []string
	for _, call := range calls {
		text := stringMustJSON(call)
		if strings.Contains(text, "Quillfeather") || !strings.Contains(text, "Thailand") {
			t.Fatal("import boundary lost privacy or legal fact")
		}
		tokens = append(tokens, confidential.TokenPattern.FindString(text))
	}
	if tokens[0] == "" || tokens[0] == tokens[1] {
		t.Fatal("independent targets reused source vocabulary")
	}
}
