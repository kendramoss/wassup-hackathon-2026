package httpapi

import (
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// A move to a plant the product does not list keeps the plan search's words
// instead of naming no country (#1377).
func TestMovePlantsKnown(t *testing.T) {
	p := domain.Product{Plants: []domain.Plant{{ID: "vn_plant", Country: "Vietnam"}}}
	if !movePlantsKnown(p, domain.Move{{Group: "pcba", ToPlant: "vn_plant"}}) {
		t.Error("a listed plant is known")
	}
	if movePlantsKnown(p, domain.Move{{Group: "pcba", ToPlant: "vn_plant"}, {Group: "lens", ToPlant: "other"}}) {
		t.Error("an unlisted plant is not known")
	}
}
