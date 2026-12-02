package extract

import (
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// #1283: an unnamed plant reads as its country, never as an invented name,
// the same as the frontend's structuredFacts.
func TestStructuredFactsWritesAnUnnamedPlantAsItsCountry(t *testing.T) {
	f := StructuredFacts(domain.Product{
		Name:       "Electric kettle",
		Components: []domain.Component{{Name: "Heating element", MadeIn: "China"}},
		Operations: []domain.Operation{{Name: "Final assembly", Plant: "p1"}},
		Plants:     []domain.Plant{{ID: "p1", Country: "Vietnam"}},
	})
	if !strings.Contains(f, "- Final assembly in Vietnam\n") || !strings.Contains(f, "Plants:\n- Vietnam\n") || strings.Contains(f, " at ") {
		t.Fatalf("facts:\n%s", f)
	}
}
