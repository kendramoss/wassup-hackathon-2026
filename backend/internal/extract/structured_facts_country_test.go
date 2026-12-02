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

// #1283: a parts list names each plant by its country ("China", "China"); the
// facts say the country once, and not again after the part's own country.
func TestStructuredFactsWritesACountryNamedPlantOnce(t *testing.T) {
	f := StructuredFacts(domain.Product{
		Name: "Hairdryer",
		Components: []domain.Component{
			{Name: "Motor", MadeIn: "China", Plant: "cn"},
			{Name: "Cord", MadeIn: "Malaysia", Plant: "th"},
		},
		Operations: []domain.Operation{{Name: "Final assembly", Plant: "th"}},
		Plants:     []domain.Plant{{ID: "cn", Name: "China", Country: "China"}, {ID: "th", Name: "thailand", Country: "Thailand"}},
	})
	for _, want := range []string{"- Motor: made in China\n", "- Cord: made in Malaysia in Thailand\n", "- Final assembly in Thailand\n", "Plants:\n- China\n- Thailand\n"} {
		if !strings.Contains(f, want) {
			t.Fatalf("want %q in facts:\n%s", want, f)
		}
	}
	if strings.Contains(f, "China, China") || strings.Contains(f, " at ") {
		t.Fatalf("facts:\n%s", f)
	}
}
