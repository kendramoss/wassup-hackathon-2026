package extract

import (
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// #1283: a plant with no name is written as its country, the same as the
// frontend's structuredFacts, never as a made-up plant name.
func TestStructuredFactsUnnamedPlant(t *testing.T) {
	f := StructuredFacts(domain.Product{
		Name:       "Kettle",
		Components: []domain.Component{{Name: "Heating element", MadeIn: "China"}},
		Operations: []domain.Operation{{Name: "Final assembly", Plant: "p1"}},
		Plants:     []domain.Plant{{ID: "p1", Country: "Vietnam"}},
	})
	if !strings.Contains(f, "- Final assembly in Vietnam\n") || !strings.Contains(f, "Plants:\n- Vietnam\n") {
		t.Fatalf("facts:\n%s", f)
	}
}
