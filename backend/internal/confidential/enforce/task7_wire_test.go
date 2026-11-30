package enforce_test

import (
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func TestTask7ProviderWireKeepsTechnicalPhraseAndRedactsParties(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "tenant-a", "task7-wire")
	content := "Primary Supplier: Hartwell Filtration\nAlternate Supplier: Kestrel Voss\n" +
		"The unit combines Carbon Filtration with UV-C LED Technology and a Water Treatment System, made in Vietnam, HTS 8421.21, qty 40.\n" +
		"The Explanatory Notes apply. Contact " + secretName + " at " + secretEmail + "."
	req := llm.Request{Model: "fixture", Messages: []llm.Message{{Role: llm.RoleUser, Content: content}}, MaxOutputTokens: 50}
	if _, err := f.model.Generate(ctx, req); err != nil {
		t.Fatal(err)
	}
	out := wire(f.lastCall(t))
	for _, keep := range []string{"UV-C LED Technology", "Water Treatment System", "Explanatory Notes", "Vietnam", "8421.21", "qty 40"} {
		if !strings.Contains(out, keep) {
			t.Errorf("public fact lost on the wire: %q", keep)
		}
	}
	mustNotContain(t, "wire", out, secretName, secretEmail, "Hartwell", "Kestrel")
	if strings.Index(out, "Vietnam") > strings.Index(out, "qty 40") {
		t.Error("order changed")
	}
}
