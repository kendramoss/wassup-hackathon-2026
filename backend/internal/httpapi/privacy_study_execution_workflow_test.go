package httpapi

import (
	"net/http"
	"os"
	"testing"
)

func TestPrivacyExecutionActualPlannerHelperAndQuiescence(t *testing.T) {
	fixture := newStudyProfileFixture(t, map[string]http.HandlerFunc{studyAliasPrimary: studyWorkflowRecordingResponse(t), studyAliasFallback: studyWorkflowRecordingResponse(t)})
	row := studyProfileRow(t, "planner")
	directory := t.TempDir()
	if os.Chmod(directory, 0700) != nil {
		t.Fatal("fixture directory")
	}
	journal, err := newStudyExecutionJournal(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	jobs := []studyExecutionJob{{CaseID: row.ID, Mode: "automatic_tokenization", Repeat: 0, Route: "planner", Supplement: &row}}
	studyExecuteCells(t, fixture.profile, journal, jobs, map[string]any{"evidence_kind": "synthetic_recording_not_model_accuracy"}, studyExecutionDispatch)
	if journal.Reason() != "" {
		t.Fatal("actual planner helper did not finish cleanly")
	}
	if len(journal.Rows(row.ID+"/automatic_tokenization/0")) == 0 {
		t.Fatal("actual planner made no captured calls")
	}
	if _, _, err := fixture.profile.terminals.execution.Enter(t.Context(), row.ID+"/automatic_tokenization/0"); err == nil {
		t.Fatal("completed workflow permits future sends")
	}
}
