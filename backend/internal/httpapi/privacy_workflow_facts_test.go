package httpapi

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/caseagent"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/clarify"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/router"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// #999: with privacy on, each model-calling workflow must still receive the
// decision facts (countries, processes, tariff code and edition, values and
// units), not only keep private names out.
const factsWithParties = "Cordless drill. Motor and gearbox made in China by Tarquin Oddleigh's plant, " +
	"injection moulded housing from Vietnam, final assembly and testing in Thailand. " +
	"HTS 8467.21.0030 (HTSUS 2026). Motor value USD 12,300 per 100 units; 4 pcs per drill, 2.5 kg. " +
	"Contact: Wendell Quillfeather, buyer@example.test."

var decisionFacts = []string{"China", "Vietnam", "Thailand", "8467.21.0030", "HTSUS 2026", "12,300", "USD", "injection moulded", "final assembly", "2.5 kg"}
var privateFacts = []string{"Oddleigh", "Quillfeather", "buyer@example.test"}

func checkProvider(t *testing.T, name string, calls []llm.Request, keep []string) {
	t.Helper()
	if len(calls) == 0 {
		t.Fatalf("%s: no call reached the provider", name)
	}
	var all strings.Builder
	for _, c := range calls {
		all.WriteString(stringMustJSON(c))
	}
	payload := all.String()
	for _, v := range privateFacts {
		if strings.Contains(payload, v) {
			t.Errorf("%s: %q reached the provider", name, v)
		}
	}
	for _, v := range keep {
		if !strings.Contains(payload, v) {
			t.Errorf("%s: lost %q at the provider:\n%s", name, v, payload)
		}
	}
}

func predictBodyWith(facts string) string {
	return `{"facts":` + stringMustJSON(facts) + `,"date":"2026-11-01"}`
}

func TestPrivacyRouterReceivesTheDecisionFacts(t *testing.T) {
	raw := llm.FakeText(`{"route":"substantial_transformation","subfamily":"power_tools","regime":"substantial_transformation","reason":"tool"}`)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		d.Router = router.New(d.Privacy.GuardModel(raw, "router"), "m", 512)
	})
	code, out := hs.do(t, "POST", "/v1/cases/predict", predictBodyWith(factsWithParties))
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	checkProvider(t, "router", raw.Calls(), decisionFacts)
}

func TestPrivacyClarifierReceivesTheDecisionFacts(t *testing.T) {
	raw := llm.FakeText(`{"on_point":false,"on_point_reason":"different motor","questions":["Where is the motor wound?"]}`)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		d.Engine = &fakeEngine{conf: 0.4}
		d.Clarifier = clarify.New(d.Privacy.GuardModel(raw, "clarify"), "m", 512)
	})
	code, out := hs.do(t, "POST", "/v1/cases/predict", predictBodyWith(factsWithParties))
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	checkProvider(t, "clarifier", raw.Calls(), decisionFacts)
}

func TestPrivacyCaseChatReceivesTheDecisionFacts(t *testing.T) {
	var raw *llm.Fake
	var mu sync.Mutex
	step := 0
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		raw = &llm.Fake{Respond: func(llm.Request) (llm.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			step++
			if step == 1 {
				return llm.Response{ToolCalls: []llm.ToolCall{{ID: "call_1", Name: "get_case", Args: []byte(`{}`)}}}, nil
			}
			return llm.Response{Text: "The motor decides it. Confirm with a broker."}, nil
		}}
		d.Agent = caseagent.New(d.Privacy.GuardModel(raw, "agent"), "fake", privacyLocalSearch{}, NewCasePredictor(*d))
	})
	code, out := hs.do(t, "POST", "/v1/cases/predict", predictBodyWith(factsWithParties))
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	code, out = hs.do(t, "POST", "/v1/cases/"+out["id"].(string)+"/ask", `{"question":"Which part decides the origin?"}`)
	if code != 200 {
		t.Fatalf("ask %d %v", code, out)
	}
	checkProvider(t, "case chat", raw.Calls(), decisionFacts)
}

// The AD/CVD scope reader gets the part, its country and tariff code, never
// the supplier's or contact's name.
func TestPrivacyScopeReaderReceivesTheDecisionFacts(t *testing.T) {
	withCaseTimes(t, 5*time.Second, 120*time.Second)
	e := newPrivacyReadEnv(t)
	close(e.model.gate)
	c := store.Case{ID: "c1", Owner: "o1", Product: &domain.Product{
		Name:       "Stone saw for Wendell Quillfeather",
		Components: []domain.Component{{Name: "diamond blade", MadeIn: "China", HTS: "8202.39.00.00", Plant: "p1"}},
		Plants:     []domain.Plant{{ID: "p1", Name: "Tarquin Oddleigh works", Country: "China"}},
	}}
	if err := e.cs.Put(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	e.read(t, c, false)
	e.await(t, e.finished, "the check to end")
	e.model.smu.Lock()
	calls := append([]llm.Request(nil), e.model.seen...)
	e.model.smu.Unlock()
	checkProvider(t, "scope reader", calls, []string{"diamond blade", "China"})
}

// Public order names and scope text are not private: they must reach the
// reader as written. "Diamond Sawblades and Parts Thereof" was sent as two
// [PERSON_…] tokens.
func TestPrivacyScopeReaderKeepsPublicOrderText(t *testing.T) {
	withCaseTimes(t, 5*time.Second, 120*time.Second)
	e := newPrivacyReadEnv(t)
	close(e.model.gate)
	c := e.newCase(t, "c1", "o1")
	e.read(t, c, false)
	e.await(t, e.finished, "the check to end")
	e.model.smu.Lock()
	calls := append([]llm.Request(nil), e.model.seen...)
	e.model.smu.Unlock()
	checkProvider(t, "scope reader", calls, []string{"Diamond Sawblades and Parts Thereof", "diamond sawblades and parts thereof", "A-570-900"})
}

// Marking the order text public must not open the customer's part text: a
// name in the part description is still hidden.
func TestPrivacyScopeReaderStillHidesNamesInThePartText(t *testing.T) {
	withCaseTimes(t, 5*time.Second, 120*time.Second)
	e := newPrivacyReadEnv(t)
	close(e.model.gate)
	c := store.Case{ID: "c1", Owner: "o1", Product: &domain.Product{
		Name:       "Stone saw",
		Components: []domain.Component{{Name: "diamond blade from Tarquin Oddleigh (buyer@example.test)", MadeIn: "China", HTS: "8202.39.00.00"}},
	}}
	if err := e.cs.Put(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	e.read(t, c, false)
	e.await(t, e.finished, "the check to end")
	e.model.smu.Lock()
	calls := append([]llm.Request(nil), e.model.seen...)
	e.model.smu.Unlock()
	checkProvider(t, "scope reader", calls, []string{"diamond blade", "Diamond Sawblades and Parts Thereof"})
}

// What-if scenarios: each scenario's facts reach the models with the names
// hidden and the decision facts intact.
func TestPrivacyScenariosReceiveTheDecisionFacts(t *testing.T) {
	raw := llm.FakeText(`{"route":"substantial_transformation","subfamily":"power_tools","regime":"substantial_transformation","reason":"tool"}`)
	var hs harness
	hs = newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		d.Router = router.New(d.Privacy.GuardModel(raw, "router"), "m", 512)
	})
	code, out := hs.do(t, "POST", "/v1/cases/predict", predictBodyWith("Cordless drill, motor made in China."))
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	before := len(raw.Calls())
	body := `{"scenarios":[{"label":"Thailand motor","facts":` + stringMustJSON(factsWithParties) + `}]}`
	code, out = hs.do(t, "POST", "/v1/cases/"+out["id"].(string)+"/scenarios", body)
	if code != 200 {
		t.Fatalf("scenarios %d %v", code, out)
	}
	checkProvider(t, "scenarios router", raw.Calls()[before:], decisionFacts)
	seen := hs.engine.last.Facts
	for _, v := range privateFacts {
		if strings.Contains(seen, v) {
			t.Errorf("scenarios engine saw %q", v)
		}
	}
	for _, v := range decisionFacts {
		if !strings.Contains(seen, v) {
			t.Errorf("scenarios engine lost %q: %s", v, seen)
		}
	}
}

// Answers recheck: the answers join the facts and the clarifier gets both.
func TestPrivacyAnswersRecheckReceivesTheDecisionFacts(t *testing.T) {
	raw := llm.FakeText(`{"on_point":false,"on_point_reason":"different motor","questions":["Where is the motor wound?"]}`)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		d.Engine = &fakeEngine{conf: 0.4}
		d.Clarifier = clarify.New(d.Privacy.GuardModel(raw, "clarify"), "m", 512)
	})
	code, out := hs.do(t, "POST", "/v1/cases/predict", predictBodyWith(factsWithParties))
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	before := len(raw.Calls())
	answer := `{"answers":[{"question":"Where is the motor wound?","answer":"The stator is wound in Malaysia by Wendell Quillfeather's team; 120 turns of copper wire."}]}`
	code, out = hs.do(t, "POST", "/v1/cases/"+out["id"].(string)+"/answers", answer)
	if code != 200 {
		t.Fatalf("answers %d %v", code, out)
	}
	checkProvider(t, "answers recheck", raw.Calls()[before:], append([]string{"Malaysia", "stator", "120 turns", "copper wire"}, decisionFacts...))
}
