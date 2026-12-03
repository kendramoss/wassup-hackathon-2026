package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
)

type checkEngine struct{ p domain.Prediction }

func (e checkEngine) Predict(context.Context, domain.Case) (engine.Result, error) {
	p := e.p
	p.KeyFactors = append([]string(nil), e.p.KeyFactors...)
	p.Trace = domain.Trace{Provider: "fake", ModelID: "gemini-4-argon"}
	return engine.Result{Prediction: p}, nil
}

type originPrecedents map[string]string

func (o originPrecedents) Get(id string) (domain.Ruling, bool) {
	org, ok := o[id]
	return domain.Ruling{ID: id, Subject: "Heat gun", Origin: org}, ok
}

const checkFacts = "Heat gun. Steel barrel, plastic handle and heating element made in China; trigger switch from Thailand; final assembly in Thailand."

func checkHarness(t *testing.T, p domain.Prediction) harness {
	t.Helper()
	return newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.AnswerChecksOff = false
		d.Engine = checkEngine{p}
		d.Precedents = originPrecedents{"N357771": "China", "N350001": "Thailand"}
	})
}

func predictTriage(t *testing.T, hs harness) (map[string]any, map[string]any) {
	t.Helper()
	code, out := hs.do(t, "POST", "/v1/cases/predict", predictBodyWith(checkFacts))
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	tr, _ := out["triage"].(map[string]any)
	pred, _ := out["prediction"].(map[string]any)
	return tr, pred
}

func TestAnswerCheckInventedPartsGoToReview(t *testing.T) {
	hs := checkHarness(t, domain.Prediction{Origin: "Thailand", Confidence: 0.95, KeyFactors: []string{"electric motor, PCBA", "steel barrel"}, CitedRulings: []string{"N350001"}})
	tr, pred := predictTriage(t, hs)
	if tr["route"] != "needs_review" || !strings.Contains(tr["reason"].(string), "not in your list") {
		t.Fatalf("triage = %v, want review for invented parts", tr)
	}
	if c, _ := pred["confidence"].(float64); c > ReviewConfidenceCap {
		t.Fatalf("confidence %v not capped", c)
	}
	kf, _ := pred["key_factors"].([]any)
	for _, f := range kf {
		if strings.Contains(f.(string), "PCBA") {
			t.Fatalf("ungrounded factor kept: %v", kf)
		}
	}
}

func TestAnswerCheckGroundedAnswerStands(t *testing.T) {
	hs := checkHarness(t, domain.Prediction{Origin: "Thailand", Confidence: 0.95, KeyFactors: []string{"Heating elements and barrels", "final assembly in Thailand"}, CitedRulings: []string{"N350001"}})
	tr, pred := predictTriage(t, hs)
	if tr["route"] != "auto" {
		t.Fatalf("triage = %v, want auto", tr)
	}
	if c, _ := pred["confidence"].(float64); c != 0.95 {
		t.Fatalf("confidence %v changed", c)
	}
}

func TestAnswerCheckCitedRulingHeldOtherOrigin(t *testing.T) {
	hs := checkHarness(t, domain.Prediction{Origin: "Thailand", Confidence: 0.95, KeyFactors: []string{"final assembly"}, CitedRulings: []string{"N357771"}})
	tr, pred := predictTriage(t, hs)
	if tr["route"] != "needs_review" || !strings.Contains(tr["reason"].(string), "different origin") {
		t.Fatalf("triage = %v, want review for contradicting ruling", tr)
	}
	if c, _ := pred["confidence"].(float64); c > ReviewConfidenceCap {
		t.Fatalf("confidence %v not capped", c)
	}
}

func TestAnswerCheckCitedRulingAgrees(t *testing.T) {
	hs := checkHarness(t, domain.Prediction{Origin: "China", Confidence: 0.95, KeyFactors: []string{"final assembly"}, CitedRulings: []string{"N357771"}})
	if tr, _ := predictTriage(t, hs); tr["route"] != "auto" {
		t.Fatalf("triage = %v, want auto", tr)
	}
}

func TestAnswerCheckMeaninglessPartNames(t *testing.T) {
	c := domain.Case{Facts: "x", Product: &domain.Product{Components: []domain.Component{{Name: "???"}, {Name: "-"}, {Name: "123"}}}}
	cal := 0.95
	p := domain.Prediction{Origin: "China", Confidence: 0.95, CalibratedConfidence: &cal, KeyFactors: []string{"electric motor, PCBA"}}
	reason := checkAnswer(c, &p, nil, false)
	if !strings.Contains(reason, "do not describe a part") || !strings.Contains(reason, "not in your list") {
		t.Fatalf("reason = %q", reason)
	}
	if *p.CalibratedConfidence != ReviewConfidenceCap || p.Confidence != 0.95 {
		t.Fatalf("calibrated %v stated %v", *p.CalibratedConfidence, p.Confidence)
	}
}

func TestAnswerCheckRejectsMeaninglessNamesAtTheAPI(t *testing.T) {
	hs := newHarness(t, RegimeGeneral)
	body := `{"date":"2026-11-01","facts":"x","product":{"name":"Heat gun","plants":[{"id":"p1","name":"Plant","country":"Thailand"}],"components":[{"name":"???","made_in":"China"},{"name":"-","made_in":"China"},{"name":"123","made_in":"China"}],"operations":[{"name":"assembly","plant":"p1"}]}}`
	code, out := hs.do(t, "POST", "/v1/cases/predict", body)
	if code != 400 {
		t.Fatalf("predict %d %v, want 400", code, out)
	}
}

func TestInventsStoryVagueParts(t *testing.T) {
	c := domain.Case{Product: &domain.Product{
		Name:       "Gadget",
		Plants:     []domain.Plant{{ID: "p1", Name: "Plant A", Country: "China"}, {ID: "p2", Name: "Plant B", Country: "Vietnam"}, {ID: "p3", Name: "Plant C", Country: "Thailand"}},
		Components: []domain.Component{{Name: "aa", MadeIn: "China"}, {Name: "bb", MadeIn: "Vietnam"}},
		Operations: []domain.Operation{{Name: "Final assembly", Plant: "p3"}},
	}}
	bad := domain.Prediction{Origin: "China", DecisiveStep: "Manufacturing of the core functional components (motor, PCBA, gearbox) and final assembly in China"}
	if !inventsStory(c, bad) {
		t.Fatal("invented parts not caught")
	}
	wrongPlace := domain.Prediction{Origin: "Japan", DecisiveStep: "Final assembly in Japan"}
	if !inventsStory(c, wrongPlace) {
		t.Fatal("assembly country with no plant not caught")
	}
	ok := domain.Prediction{Origin: "Thailand", DecisiveStep: "Final assembly in Thailand", KeyFactors: []string{"aa from China"}}
	if inventsStory(c, ok) {
		t.Fatal("grounded answer flagged")
	}
	p := bad
	p.Confidence = 0.9
	if r := checkAnswer(c, &p, nil, true); !strings.Contains(r, VagueReason) || p.DecisiveStep != VagueReason || p.Confidence > ReviewConfidenceCap {
		t.Fatalf("reason %q step %q conf %v", r, p.DecisiveStep, p.Confidence)
	}
}
