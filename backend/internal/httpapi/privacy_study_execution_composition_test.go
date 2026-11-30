package httpapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

func TestPrivacyExecutionCompletePipeAndActualHelpersSynthetic(t *testing.T) {
	grant := liveFixtureGrant(t)
	helper, programmeID, programmeHash, _ := temporaryProgrammeSpent(t, true, "0")
	grant["helper"] = helper
	publicFixture := grant["admission"].(map[string]any)
	publicFixture["programme"] = map[string]any{"programme_id": programmeID, "coordinator_sha256": programmeHash, "ceiling_usd": "1000"}
	delete(publicFixture, "admission_sha256")
	publicFixture["admission_sha256"] = liveFixtureHash(publicFixture)
	var profileData map[string]any
	if json.Unmarshal(liveProfileBytes(t), &profileData) != nil {
		t.Fatal("profile fixture")
	}
	grant["profile"] = profileData
	raw, _ := json.Marshal(grant)
	root := t.TempDir()
	directory := filepath.Join(root, "eval", "privacy")
	if os.MkdirAll(directory, 0700) != nil {
		t.Fatal("fixture source")
	}
	script := "import os\nos.write(3, b" + strconv.Quote(string(raw)) + ")\n"
	if os.WriteFile(filepath.Join(directory, "live_admission.py"), []byte(script), 0600) != nil {
		t.Fatal("fixture authorizer")
	}
	journalDir := t.TempDir()
	if err := os.Chmod(journalDir, 0700); err != nil {
		t.Fatal(err)
	}
	journal, err := newStudyExecutionJournal(journalDir)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	profile, public, err := newStudyAdmittedRuntime(context.Background(), root, []byte(`{}`), journal.Capture)
	if err != nil || len(public) == 0 {
		t.Fatal("private pipe composition failed")
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model string `json:"model"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Error("request")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": request.Model, "choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": `{"origin_country":"Mexico","essential_character":"motor","decisive_step":"assembly","confidence":0.7,"reasoning":"manufacturing"}`}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}})
	}))
	defer server.Close()
	transport := server.Client().Transport.(*http.Transport).Clone()
	target := strings.TrimPrefix(server.URL, "https://")
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}
	defer transport.CloseIdleConnections()
	for _, gateway := range profile.terminals.byAlias {
		gateway.client.Transport = transport
	}
	profile.recordingOperationalPacing()
	var jobs []studyExecutionJob
	date := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, mode := range []string{"original", "automatic_tokenization", "stronger_minimization"} {
		for repeat := 0; repeat < 3; repeat++ {
			jobs = append(jobs, studyExecutionJob{CaseID: "synthetic-root", Mode: mode, Repeat: repeat, Route: "general", Case: domain.Case{ID: "synthetic-root", Facts: "Supplier: Cedar Arc Industries\nMotor assembly takes place in Mexico.", Date: date, Exclude: []string{"H000003"}}})
		}
	}
	admission := map[string]any{"evidence_kind": "synthetic_recording_not_model_accuracy", "study_binding": map[string]any{"fixture": true}}
	dispatch := func(t *testing.T, p *studyRuntimeProfile, job studyExecutionJob) (map[string]any, error) {
		retr := &utilityRecordingRetriever{rulings: []domain.Ruling{{ID: "H000001", Date: date.Add(-24 * time.Hour), Facts: "Earlier public assembly facts.", Origin: "Mexico", Holding: "Public precedent holding."}}}
		result, err := runStudyUtilityCellProfile(t, p, job.Mode, job.Repeat, job.Case, retr)
		return studyExecutionAnswer(result.Prediction, "general", "answered"), err
	}
	studyExecuteCells(t, profile, journal, jobs, admission, dispatch)
	if journal.Reason() != "" {
		t.Fatal("fixture run halted")
	}
	for _, job := range jobs {
		cell := job.CaseID + "/" + job.Mode + "/" + strconv.Itoa(job.Repeat)
		attempts := journal.Rows(cell)
		if len(attempts) != 1 || attempts[0].Status != "answered" {
			t.Fatal("not every mode/repeat made a fresh actual SDK call")
		}
		if job.Mode != "original" && strings.Contains(attempts[0].RequestBody, "Cedar Arc Industries") {
			t.Fatal("protected helper lost boundary")
		}
	}
}
