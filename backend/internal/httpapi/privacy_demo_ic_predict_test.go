package httpapi

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
)

// Live on undelabs.dev (#1210): the check on the integrated circuits example
// was refused as privacy blocked. "Integrated" in the rendered facts was read
// as a company when the case was dispatched, and precedent search did not
// know the token that projection had just minted.
func TestIntegratedCircuitExampleChecks(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
		day := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
		idx := retrieval.NewBM25([]domain.Ruling{
			{ID: "N333677", Date: day("2023-05-01"), Facts: "Integrated circuit wafers are fabricated in South Korea and diced and packaged in China.\n", Holding: "South Korea."},
			{ID: "N350002", Date: day("2023-06-01"), Facts: "A heat gun motor is made in Thailand.\n", Holding: "Thailand."},
		}, engine.PrecedentText)
		model := d.Privacy.GuardModel(&llm.Fake{Respond: func(r llm.Request) (llm.Response, error) {
			mu.Lock()
			sent = append(sent, stringMustJSON(r))
			mu.Unlock()
			return llm.Response{Text: `{"origin_country":"South Korea","essential_character":"wafer","decisive_step":"wafer fabrication in South Korea","flip":null,"confidence":0.97,"reasoning":"As N333677."}`}, nil
		}}, "engine")
		d.Engine = engine.New(model, idx, engine.Options{Model: "gemini-4-argon", K: 2, MaxOutputTokens: 8000})
	})
	demo := findDemoByID(mustDemos(t), "integrated-circuit-2023")
	if demo == nil {
		t.Fatal("demo missing")
	}
	var in map[string]any
	if err := json.Unmarshal(demo.Predict, &in); err != nil {
		t.Fatal(err)
	}
	in["display_name"] = demo.Title
	if c, out := hs.doAs(t, "POST", "/v1/cases/predict", stringMustJSON(in), user("zoe")); c != 201 {
		t.Fatalf("predict %d %v", c, out)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) == 0 {
		t.Fatal("no model call")
	}
	for _, s := range sent {
		if !strings.Contains(s, "Integrated circuits (flip-chip)") {
			t.Errorf("product name masked in the model request:\n%s", s)
		}
	}
}
