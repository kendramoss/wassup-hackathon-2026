package httpapi

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/caseagent"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/verifier"
	"strings"
	"sync"
	"testing"
	"time"
)

type privacyLocalSearch struct{}

func (privacyLocalSearch) Search(context.Context, string, time.Time, map[string]bool) ([]verifier.Hit, error) {
	return nil, nil
}
func (privacyLocalSearch) Read(context.Context, string, time.Time, map[string]bool) (string, error) {
	return "", nil
}
func TestPrivacyRealADKToolAndNestedWhatIfKeepTheOperationAndSanitizedState(t *testing.T) {
	var raw *llm.Fake
	step := 0
	var mu sync.Mutex
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		raw = &llm.Fake{Respond: func(llm.Request) (llm.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			step++
			switch step {
			case 1:
				return llm.Response{ToolCalls: []llm.ToolCall{{ID: "call_1", Name: "get_case", Args: []byte(`{}`)}}}, nil
			case 2:
				return llm.Response{ToolCalls: []llm.ToolCall{{ID: "call_2", Name: "what_if", Args: []byte(`{"change":"Contact: Wendell Quillfeather","facts":"Contact: Wendell Quillfeather at buyer@example.test. Motor made in Thailand."}`)}}}, nil
			default:
				return llm.Response{Text: "The revised motor is made in Thailand. Confirm with a broker."}, nil
			}
		}}
		d.Agent = caseagent.New(d.Privacy.GuardModel(raw, "agent-capture"), "fake", privacyLocalSearch{}, NewCasePredictor(*d))
	})
	code, out := hs.do(t, "POST", "/v1/cases/predict", `{"facts":"Contact: Tarquin Oddleigh at contact@example.test. Motor made in China.","date":"2026-01-01"}`)
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	id := out["id"].(string)
	code, out = hs.do(t, "POST", "/v1/cases/"+id+"/ask", `{"question":"What if the motor were made in Thailand?"}`)
	if code != 200 || len(raw.Calls()) != 3 {
		t.Fatalf("ADK %d %v raw calls %d", code, out, len(raw.Calls()))
	}
	if strings.Contains(hs.engine.last.Facts, "Quillfeather") {
		t.Fatal("nested workflow saw raw tool arguments")
	}
	for _, req := range raw.Calls() {
		payload := stringMustJSON(req)
		if strings.Contains(payload, "Oddleigh") || strings.Contains(payload, "Quillfeather") || strings.Contains(payload, "buyer@example.test") {
			t.Fatal("raw value crossed an ADK model turn")
		}
	}
	if strings.Contains(stringMustJSON(out["reply"]), "Quillfeather") {
		t.Fatal("nested what-if state retained raw tool input")
	}
}
