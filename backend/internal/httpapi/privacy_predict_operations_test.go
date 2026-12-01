package httpapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

const heatGunNoOps = `{"date":"2026-01-14","family":"motorised_tools_small_appliances","product":{"name":"Heat gun 12.5 A","components":[{"name":"motor and fan","made_in":"China"},{"name":"circuit board","made_in":"China"},{"name":"housing","made_in":"Thailand"}]}}`
const heatGunWithOps = `{"date":"2026-01-14","family":"motorised_tools_small_appliances","product":{"name":"Heat gun 12.5 A","components":[{"name":"motor and fan","made_in":"China"},{"name":"circuit board","made_in":"China"},{"name":"housing","made_in":"Thailand"}],"plants":[{"id":"assembly","name":"Assembly plant","country":"Thailand"}],"operations":[{"name":"Final assembly","plant":"assembly"}]}}`

// guardedEngine sends each case to a model through the privacy guard, with the
// instruction text a real engine has: it says "assembly" (the plant id the
// check form sends) in its own words.
type guardedEngine struct {
	*fakeEngine
	model  llm.Model
	system string
	user   string
}

func (g *guardedEngine) Predict(ctx context.Context, c domain.Case) (engine.Result, error) {
	b, _ := json.Marshal(c)
	content := string(b) + g.user
	if _, err := g.model.Generate(ctx, llm.Request{Model: "fake", System: g.system, Messages: []llm.Message{{Role: llm.RoleUser, Content: content}}}); err != nil {
		return engine.Result{}, err
	}
	return g.fakeEngine.Predict(ctx, c)
}

func guardedHarness(t *testing.T, strict bool, user string) harness {
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = strict, true
		enableWorkflowPrivacy(t, d)
		d.Engine = &guardedEngine{fakeEngine: &fakeEngine{conf: 0.9}, model: d.Privacy.GuardModel(llm.FakeText("{}"), "engine"),
			system: "Decide the origin. Work that is mere assembly, such as final assembly of parts, is usually not enough.", user: user}
	})
	return hs
}

// Live on undelabs.dev: a check with an assembly step answered 422
// privacy_blocked and the same parts without it answered 201. The plant id
// "assembly" is a plain word, and the engine's own instructions use it.
func TestPredictWithAnOperationIsNotRefusedWithPrivacyOn(t *testing.T) {
	for _, strict := range []bool{false, true} {
		hs := guardedHarness(t, strict, "")
		for who, hdr := range map[string]map[string]string{"admin": {"X-Admin-Token": testAdmin}, "user": user("zoe")} {
			for name, body := range map[string]string{"no operations": heatGunNoOps, "with operations": heatGunWithOps} {
				if code, out := hs.doAs(t, "POST", "/v1/cases/predict", body, hdr); code != 201 {
					t.Errorf("strict=%v %s %s: %d %v", strict, who, name, code, out)
				}
			}
			if code, out := hs.doAs(t, "GET", "/v1/cases", "", hdr); code != 200 {
				t.Errorf("strict=%v %s list: %d %v", strict, who, code, out)
			}
		}
	}
}

// The relaxation is for the server's own instruction text only: the plant id
// in a string a user supplied is still held back.
func TestPlantIDInUserTextStillBlockedWithPrivacyOn(t *testing.T) {
	hs := guardedHarness(t, true, " ask about assembly")
	if code, out := hs.doAs(t, "POST", "/v1/cases/predict", heatGunWithOps, user("zoe")); code != 422 {
		t.Errorf("a plant id in user text reached the model: %d %v", code, out)
	}
}
