package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPrivacySupplementalWorkflowUsesRealChatAndPlanner(t *testing.T) {
	rows, err := readStudySupplemental()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Route != "chat" && row.Route != "planner" && row.Route != "mcp-source" {
			continue
		}
		t.Run(row.Route, func(t *testing.T) {
			m, _, _ := gatewayFixture(t, studyWorkflowRecordingResponse(t))
			m.cfg.MaxOutputTokens = 8192
			m.cfg.MaxCellAttempts = 64
			result, err := runStudySupplementalCell(t, row, "automatic_tokenization", 0, m)
			if err != nil || result.Outcome != "answered" {
				t.Fatalf("workflow not executed: %v %+v", err, result)
			}
			captures := *m.captureForTest
			if len(captures) < 2 {
				t.Fatal("actual nested workflows did not reach SDK")
			}
			initial := captures[0].RequestBody
			if !strings.Contains(initial, "China") || !strings.Contains(initial, "Thailand") || !strings.Contains(strings.ToLower(initial), "motor") {
				t.Fatal("input contact overlay displaced the source manufacturing facts")
			}
			var payload strings.Builder
			for _, a := range captures {
				payload.WriteString(a.RequestBody)
			}
			for _, party := range []string{"Zevral", "Quencrest", "route@suppl.example.com"} {
				if strings.Contains(payload.String(), party) {
					t.Fatal("private workflow input reached raw SDK")
				}
			}
			if row.Route != "planner" && !strings.Contains(payload.String(), "get_case") {
				t.Fatal("actual agent tool protocol missing")
			}
		})
	}
}

func TestPrivacySupplementalOriginalSemanticCoreIsExplicitlyDifferentTransport(t *testing.T) {
	rows, err := readStudySupplemental()
	if err != nil {
		t.Fatal(err)
	}
	var row studySupplemental
	for _, candidate := range rows {
		if candidate.Route == "chat" {
			row = candidate
		}
	}
	for _, mode := range []string{"original", "stronger_minimization"} {
		t.Run(mode, func(t *testing.T) {
			m, _, _ := gatewayFixture(t, studyWorkflowRecordingResponse(t))
			m.cfg.MaxOutputTokens = 8192
			m.cfg.MaxCellAttempts = 64
			result, err := runStudySupplementalCell(t, row, mode, 1, m)
			if err != nil {
				t.Fatal(err)
			}
			captured := ""
			for _, attempt := range *m.captureForTest {
				captured += attempt.RequestBody
			}
			if mode == "original" {
				if result.TransportDifference == "" || !strings.Contains(captured, "Quencrest") {
					t.Fatal("original baseline was silently minimized or path difference unreported")
				}
			} else if strings.Contains(captured, "Quencrest") || result.ModeInput.Policy != "closed_nondecision_values_v1" || result.ModeInput.RemovedLines <= 0 {
				t.Fatal("reviewed stronger policy did not remove its supported contact-only field")
			}
		})
	}
}

func studyWorkflowRecordingResponse(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			t.Error("recording input invalid")
			w.WriteHeader(400)
			return
		}
		isAgent, hasTools, hasToolReply := false, len(input.Tools) > 0, false
		for _, tool := range input.Tools {
			if tool.Function.Name == "get_case" {
				isAgent = true
			}
		}
		for _, message := range input.Messages {
			hasToolReply = hasToolReply || message.Role == "tool"
		}
		if isAgent {
			if !hasToolReply {
				_ = json.NewEncoder(w).Encode(map[string]any{"model": "fixture-model", "choices": []any{map[string]any{"message": map[string]any{"tool_calls": []any{map[string]any{"id": "call_read_case", "type": "function", "function": map[string]any{"name": "get_case", "arguments": "{}"}}}}, "finish_reason": "tool_calls"}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 100, "total_tokens": 200}})
			} else {
				writeStudyGatewayText(w, "The supplied manufacturing facts require review. Confirm missing material evidence.")
			}
			return
		}
		if hasTools {
			writeStudyGatewayText(w, `{"origin_a":"China","origin_b":"Thailand","changes_origin":true,"supporting_ruling":null,"counter_ruling":null,"confidence":0.6,"reasoning":"Offline compatibility response without supporting evidence."}`)
			return
		}
		writeStudyGatewayText(w, `{"origin_country":"Thailand","essential_character":"motor","decisive_step":"assembly","confidence":0.7,"reasoning":"Offline manufacturing response.","cited_rulings":[]}`)
	}
}
