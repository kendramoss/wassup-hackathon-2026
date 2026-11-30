package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestPrivacyCoreActualPetrochemicalWorkflowMakesGuardedRequest(t *testing.T) {
	jobs, err := studyExecutionPlan("../../..", "dev", "utility")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"automatic_tokenization", "stronger_minimization"} {
		t.Run(mode, func(t *testing.T) {
			var found *studyExecutionJob
			for i := range jobs {
				job := &jobs[i]
				if job.CaseID == "U-D-0031" && job.Mode == mode && job.Repeat == 0 {
					found = job
					break
				}
			}
			if found == nil {
				t.Fatal("public DEV regression source absent")
			}
			fixture := newStudyProfileFixture(t, map[string]http.HandlerFunc{
				studyAliasPrimary:  func(w http.ResponseWriter, r *http.Request) { answerGateway(w) },
				studyAliasFallback: func(w http.ResponseWriter, r *http.Request) { answerGateway(w) },
			})
			retriever, err := studyProductionIndex("general")
			if err != nil {
				t.Fatal(err)
			}
			result, err := runStudyUtilityCellProfile(t, fixture.profile, mode, 0, found.Case, retriever)
			if err != nil || result.ModelAPI == "" || fixture.rawAttempts() != 1 {
				t.Fatalf("legitimate technical input refused: attempts=%d err=%v", fixture.rawAttempts(), err)
			}
			wire := (*fixture.gateways[studyAliasPrimary].captureForTest)[0].RequestBody
			assertSemanticFixturePrivacy(t, found.CaseID, wire)
			for _, public := range []string{"EARLIER CBP RULINGS", "CBP HOLDING", "USVI", "Primary Input Components", "spark-ignition"} {
				if !strings.Contains(wire, public) {
					t.Errorf("public/manufacturing meaning lost: %s", public)
				}
			}
		})
	}
}

func assertSemanticFixturePrivacy(t *testing.T, id, wire string) {
	t.Helper()
	raw, err := os.ReadFile("../../../eval/privacy/fixtures/utility-dev.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var labels struct {
			ID      string
			Planted []struct{ Value string }
		}
		if json.Unmarshal(line, &labels) != nil {
			t.Fatal("DEV label evidence malformed")
		}
		if labels.ID != id {
			continue
		}
		if len(labels.Planted) == 0 {
			t.Fatal("privacy negative controls absent")
		}
		for _, label := range labels.Planted {
			if label.Value == "" || strings.Contains(strings.ToLower(wire), strings.ToLower(label.Value)) {
				t.Error("a planted private value reached the actual guarded wire")
			}
		}
		return
	}
	t.Fatal("DEV privacy labels absent")
}
