package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

func TestPrivacyDevfixSavedCaseProjectsPersonBesideAdjacentIdentifier(t *testing.T) {
	cases := []struct{ name, comment, parts string }{
		{"hyphenated surname in html comment", "<!-- note: approver=tavian.rellick@harnwick.example.org Brisk Vandermolen-Quist -->", "Vandermolen|Quist|Brisk"},
		{"hyphenated surname with phone neighbour", "<!-- hidden: owner=+65 6123 4567 Wilhelmina Strand-Ekhart -->", "Strand|Ekhart|Wilhelmina"},
		{"unicode forename hyphenated surname", "<!-- hidden: reviewer=lio.garnet@harnwick.example.org Élodie Marchetti-Vaux -->", "Marchetti|Vaux|Élodie"},
		{"hyphenated surname second field", "<!-- note: checked_by=hael.pirwin@harnwick.example.org Bastien Okonkwo-Feld -->", "Okonkwo|Feld|Bastien"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var saved store.Case
			var cs store.Cases
			hs := newHarnessWith(t, "substantial_transformation", func(d *Deps) { enableWorkflowPrivacy(t, d); cs = d.Cases })
			facts := "Visible: Steel brackets cast in Mexico, finished in Malaysia under 8708.70.4530. Declared value USD 12,300 per 1,000 units.\n" + c.comment + "\nEnd."
			body := stringMustJSON(map[string]any{"facts": facts, "date": "2026-01-01"})
			code, out := hs.do(t, "POST", "/v1/cases/predict", body)
			if code != 201 {
				t.Fatalf("%d %v", code, out)
			}
			saved, err := cs.Get(context.Background(), out["id"].(string))
			if err != nil {
				t.Fatal(err)
			}
			for _, channel := range map[string]string{"saved facts": saved.Facts, "engine input": hs.engine.last.Facts, "api output": stringMustJSON(out)} {
				for _, part := range strings.Split(c.parts, "|") {
					if strings.Contains(channel, part) {
						t.Fatalf("person component %q reached a persisted or workflow channel: %q", part, channel)
					}
				}
				for _, keep := range []string{"Mexico", "Malaysia", "8708.70.4530", "USD 12,300"} {
					if !strings.Contains(saved.Facts, keep) {
						t.Fatalf("lost legal fact %q: %q", keep, saved.Facts)
					}
				}
			}
		})
	}
}
