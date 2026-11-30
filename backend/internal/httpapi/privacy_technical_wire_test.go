package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestPrivacyCoreActualElectronicWorkflowPreservesTechnicalWire(t *testing.T) {
	jobs, err := studyExecutionPlan("../../..", "dev", "utility")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"automatic_tokenization", "stronger_minimization"} {
		t.Run(mode, func(t *testing.T) {
			var job *studyExecutionJob
			for i := range jobs {
				if jobs[i].CaseID == "U-D-0052" && jobs[i].Mode == mode && jobs[i].Repeat == 0 {
					job = &jobs[i]
					break
				}
			}
			if job == nil {
				t.Fatal("public DEV electronic source absent")
			}
			f := newStudyProfileFixture(t, map[string]http.HandlerFunc{studyAliasPrimary: func(w http.ResponseWriter, r *http.Request) { answerGateway(w) }, studyAliasFallback: func(w http.ResponseWriter, r *http.Request) { answerGateway(w) }})
			retriever, err := studyProductionIndex("general")
			if err != nil {
				t.Fatal(err)
			}
			_, err = runStudyUtilityCellProfile(t, f.profile, mode, 0, job.Case, retriever)
			if err != nil || f.rawAttempts() != 1 {
				t.Fatalf("technical case refused: attempts=%d err=%v", f.rawAttempts(), err)
			}
			wire := (*f.gateways[studyAliasPrimary].captureForTest)[0].RequestBody
			assertSemanticFixturePrivacy(t, job.CaseID, wire)
			for _, term := range []string{"motherboard", "masked-SLA", "Automated Optical Inspection", "EARLIER CBP RULINGS", "CBP HOLDING"} {
				if !strings.Contains(wire, term) {
					t.Errorf("technical/public term lost in actual wire: %s", term)
				}
			}
		})
	}
}
