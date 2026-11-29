package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func TestPrivacyGatewayClosedHTTPErrorsPreserveConfiguredFallbackEligibility(t *testing.T) {
	for _, status := range []int{429, 503, 504} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := 0
			primary, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"debug":"synthetic-study-key"}`))
			})
			fallback, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				_ = json.NewEncoder(w).Encode(map[string]any{"model": "fixture-fallback", "choices": []any{map[string]any{"message": map[string]any{"content": "offline fallback"}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}})
			})
			fallback.cfg.Model = "fixture-fallback"
			fallback.cfg.AllowedResolved = []string{"fixture-fallback"}
			stack := llm.WithFallback(primary, fallback, "fixture-fallback")
			response, err := stack.Generate(studyCellContext(context.Background(), "U-D-fallback/original/0"), studyRequest())
			if err != nil || calls != 1 || response.Text != "offline fallback" {
				t.Fatalf("closed status lost trusted fallback eligibility: %v calls%d", err, calls)
			}
			first := (*primary.captureForTest)[0]
			if first.ResponseBody != "" || first.HTTPStatus != status || first.Status != "error" || strings.Contains(first.ErrorClass, "synthetic-study-key") {
				t.Fatal("HTTP error capture protection weakened")
			}
		})
	}
}
func TestPrivacyGatewayClosedClientTimeoutPreservesConfiguredFallback(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	primary, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	primary.client.Timeout = 20 * time.Millisecond
	fallback, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { answerGateway(w) })
	stack := llm.WithFallback(primary, fallback, "fixture-model")
	if _, err := stack.Generate(studyCellContext(context.Background(), "U-D-timeout/original/0"), studyRequest()); err != nil || len(*fallback.captureForTest) != 1 {
		t.Fatal("closed client timeout prevented configured fallback")
	}
}
