package planner

import (
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

func TestRenderStatesTheAssemblyOfATypedProduct(t *testing.T) {
	ts, err := LoadTemplates()
	if err != nil {
		t.Fatal(err)
	}
	tpl := ts["motorised_tools_small_appliances"]
	p := domain.Product{
		Name:   "Cordless drill 18 V",
		Family: "motorised_tools_small_appliances",
		Plants: []domain.Plant{{ID: "p1", Country: "Malaysia"}},
		Components: []domain.Component{
			{Name: "Brushless motor", MadeIn: "China", Group: "motor_fan_assembly"},
			{Name: "Lithium battery pack", MadeIn: "Vietnam"},
			{Name: "Gearbox and chuck", MadeIn: "Taiwan"},
		},
		Operations: []domain.Operation{{Name: "Final assembly", Plant: "p1"}},
	}
	got := Render(p, tpl)
	for _, want := range []string{"is assembled in Malaysia", "Final assembly in Malaysia"} {
		if !strings.Contains(got, want) {
			t.Fatalf("facts lack %q:\n%s", want, got)
		}
	}
	if p.Operations[0].Group != "" {
		t.Fatal("Render changed the caller's product")
	}
}
