package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestPrivacyGatewayAbsoluteBilledBoundDoesNotChangeQualityRequest(t *testing.T) {
	m, b, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"model":"fixture-model","choices":[{"message":{"content":"manufacturing answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":2100,"completion_tokens_details":{"reasoning_tokens":2000}}}`))
	})
	// The JSON boundary exercises the future closed profile fields without a
	// compile-only missing-field RED: old code silently ignores them and fails.
	if json.Unmarshal([]byte(`{"BillingMaxInputTokens":40000,"BillingMaxOutputTokens":4096}`), &m.cfg) != nil {
		t.Fatal("synthetic profile invalid")
	}
	response, err := m.Generate(studyCellContext(context.Background(), "U-D-absolute/original/0"), studyRequest())
	if err != nil {
		t.Fatalf("documented absolute thinking bound rejected as client quality cap: %v", err)
	}
	a := (*m.captureForTest)[0]
	if a.ReservedNanos != 49_192_000 || a.CostNanos != 4_100_000 || response.Usage.OutputTokens != 2000 || len(b.settled) != 1 || a.ReservedInputTokens != 40000 || a.ReservedOutputAndThinkingTokens != 4096 || a.RequestedOutputTokens != 512 {
		t.Fatalf("absolute reserve/actual settlement inconsistent: %+v", a)
	}
	var wire struct {
		MaxTokens int `json:"max_tokens"`
	}
	if json.Unmarshal([]byte(a.RequestBody), &wire) != nil || wire.MaxTokens != 512 {
		t.Fatal("billing safety changed outbound quality settings")
	}
}

func TestPrivacyGatewayAbsoluteBillingMetadataCannotUndercutOutboundBounds(t *testing.T) {
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { t.Fatal("invalid billing profile reached wire") })
	for _, encoded := range []string{`{"BillingMaxInputTokens":1,"BillingMaxOutputTokens":4096}`, `{"BillingMaxInputTokens":40000,"BillingMaxOutputTokens":1}`, `{"BillingMaxInputTokens":40000,"BillingMaxOutputTokens":0}`} {
		cfg := m.cfg
		if json.Unmarshal([]byte(encoded), &cfg) != nil {
			t.Fatal("test profile invalid")
		}
		if _, err := newStudyGateway(cfg); err == nil {
			t.Fatal("partial or smaller-than-quality billing bound admitted")
		}
	}
}
