package httpapi

import (
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/costest"
)

// The AI cost estimate with no imports a year and no group cost says which
// input is missing, not a bare "invalid input" (4 Dec).
func TestCostEstimateNoAnchorSaysWhatIsMissing(t *testing.T) {
	msg, details := fixedErrorText(400, "invalid_input", costest.ErrNoAnchor.Error())
	if msg != "invalid input: economics:missing" {
		t.Fatalf("message %q", msg)
	}
	if f, _ := details["fields"].([]string); len(f) != 1 || f[0] != "economics:missing" {
		t.Fatalf("details %v", details)
	}
}
