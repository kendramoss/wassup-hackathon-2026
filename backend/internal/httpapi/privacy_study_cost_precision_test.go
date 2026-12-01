package httpapi

import (
	"context"
	"net/http"
	"testing"
)

func TestPrivacyGatewayFiniteBillingPrecisionRoundsUpRatherThanRejecting(t *testing.T) {
	for _, sample := range []struct {
		header string
		want   int64
	}{{"0.0010000000000001", 1_000_001}, {"1.0000000000001e-3", 1_000_001}, {"1e-3", 1_000_000}, {"0.0010000000000000000", 1_000_000}} {
		t.Run(sample.header, func(t *testing.T) {
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Litellm-Response-Cost", sample.header)
				answerGateway(w)
			})
			if _, err := m.Generate(studyCellContext(context.Background(), "U-D-price/original/0"), studyRequest()); err != nil {
				t.Fatalf("ordinary finite provider float-decimal was rejected: %v", err)
			}
			receipt := (*m.captureForTest)[0]
			if receipt.ReportedCostNanos == nil || *receipt.ReportedCostNanos != sample.want || receipt.CostNanos != sample.want {
				t.Fatal("reported billed amount was rounded down or lost")
			}
		})
	}
}
