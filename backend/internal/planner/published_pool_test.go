package planner

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/corpus"
)

// withoutPromoted drops the rulings added to the pool after these frozen
// development artifacts were written (eval/rescore/promoted.json, #943), so a
// monthly promotion does not change their retrieval figures.
func withoutPromoted(t *testing.T, labels []corpus.Label) []corpus.Label {
	t.Helper()
	b, err := os.ReadFile("../../../eval/rescore/promoted.json")
	if err != nil {
		if os.IsNotExist(err) {
			return labels
		}
		t.Fatal(err)
	}
	var man struct {
		Promotions []struct {
			Rulings []string `json:"rulings"`
		} `json:"promotions"`
	}
	if err := json.Unmarshal(b, &man); err != nil {
		t.Fatal(err)
	}
	drop := map[string]bool{}
	for _, p := range man.Promotions {
		for _, id := range p.Rulings {
			drop[id] = true
		}
	}
	var out []corpus.Label
	for _, l := range labels {
		if !drop[l.Ruling] {
			out = append(out, l)
		}
	}
	return out
}
