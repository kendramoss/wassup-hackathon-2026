package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPrivacyGatewayMixedLiteralPercentCannotDisableOperationalInspection(t *testing.T) {
	for _, kind := range []string{"key", "nested", "html", "json", "host", "endpoint", "malformed-noise"} {
		t.Run(kind, func(t *testing.T) {
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				encoded := "%73ynthetic-study-key"
				switch kind {
				case "nested":
					encoded = "%2573ynthetic-study-key"
				case "html":
					encoded = "&#37;73ynthetic-study-key"
				case "json":
					encoded = string(rune(92)) + "u002573ynthetic-study-key"
				case "host":
					encoded = strings.ReplaceAll(r.Host, ".", "%2E")
				case "endpoint":
					encoded = "http%3A%2F%2F" + strings.ReplaceAll(r.Host, ".", "%2E") + "%2Fv1%2Fchat%2Fcompletions"
				}
				noise := "Yield 95%; "
				if kind == "malformed-noise" {
					noise += "%XX %2 %; "
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"model": "fixture-model", "choices": []any{map[string]any{"message": map[string]any{"content": noise + encoded}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}})
			})
			response, err := m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest())
			a := (*m.captureForTest)[0]
			if err == nil || response.Text != "" || a.ResponseBody != "" || a.Status != "error" || !a.Sent || a.CostNanos <= 0 {
				t.Fatal("literal percent disabled supported escaped-span inspection")
			}
		})
	}
}

func TestPrivacyGatewayLegitimateLiteralPercentAnswerRemainsUnchanged(t *testing.T) {
	const answer = "Yield 95%; material loss 5%. Manufacturing in Vietnam. A literal %XX is not an escape."
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "fixture-model", "choices": []any{map[string]any{"message": map[string]any{"content": answer}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}})
	})
	response, err := m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest())
	if err != nil {
		t.Fatal(err)
	}
	a := (*m.captureForTest)[0]
	var captured struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal([]byte(a.ResponseBody), &captured) != nil || len(captured.Choices) != 1 || response.Text != answer || captured.Choices[0].Message.Content != answer || a.Status != "answered" {
		t.Fatal("legitimate percentage answer changed")
	}
}
