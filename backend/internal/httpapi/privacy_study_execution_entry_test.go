package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/corpus"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

type studyExecutionJob struct {
	CaseID     string             `json:"case_id"`
	Mode       string             `json:"mode"`
	Repeat     int                `json:"repeat"`
	Route      string             `json:"route"`
	Case       domain.Case        `json:"-"`
	Supplement *studySupplemental `json:"-"`
}
type studyExecutionFixture struct {
	ID         string `json:"id"`
	Split      string `json:"split"`
	Payload    string `json:"payload"`
	PayloadSHA string `json:"payload_sha256"`
	Source     struct {
		Ruling string `json:"ruling"`
	} `json:"source"`
}

func studyExecutionFixtures(root, phase, kind string) ([]studyExecutionFixture, error) {
	if (phase != "dev" && phase != "reserved") || (kind != "utility" && kind != "transport") {
		return nil, errStudyGateway
	}
	name := kind + "-" + phase + ".jsonl"
	protocolRaw, err := studyExecutionRead(filepath.Join(root, "eval/privacy/protocol.json"), 1<<20)
	if err != nil {
		return nil, err
	}
	var protocol struct {
		Fixtures map[string]struct {
			SHA  string `json:"sha256"`
			Rows int    `json:"rows"`
		} `json:"fixtures"`
	}
	if json.Unmarshal(protocolRaw, &protocol) != nil {
		return nil, errStudyGateway
	}
	expected, ok := protocol.Fixtures[name]
	if !ok {
		return nil, errStudyGateway
	}
	raw, err := studyExecutionRead(filepath.Join(root, "eval/privacy/fixtures", name), 32<<20)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != expected.SHA {
		return nil, errStudyGateway
	}
	var rows []studyExecutionFixture
	s := bufio.NewScanner(bytes.NewReader(raw))
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		var row studyExecutionFixture
		if json.Unmarshal(s.Bytes(), &row) != nil || row.Split != phase {
			return nil, errStudyGateway
		}
		sum := sha256.Sum256([]byte(row.Payload))
		if hex.EncodeToString(sum[:]) != row.PayloadSHA {
			return nil, errStudyGateway
		}
		rows = append(rows, row)
	}
	if s.Err() != nil || len(rows) != expected.Rows {
		return nil, errStudyGateway
	}
	return rows, nil
}

func studyExecutionContract(root string) ([]string, string, error) {
	raw, err := studyExecutionRead(filepath.Join(root, "eval/privacy/supplement-execution.json"), 1<<20)
	if err != nil {
		return nil, "", err
	}
	hash, err := parseStudySupplementContract(raw)
	if err != nil {
		return nil, "", err
	}
	var contract struct {
		IDs []string `json:"case_ids"`
	}
	if json.Unmarshal(raw, &contract) != nil {
		return nil, "", errStudyGateway
	}
	return contract.IDs, hash, nil
}

func studyExecutionPlan(root, phase, population string) ([]studyExecutionJob, error) {
	modes := []string{"original", "automatic_tokenization", "stronger_minimization"}
	var jobs []studyExecutionJob
	if population == "utility" {
		fixtures, err := studyExecutionFixtures(root, phase, "utility")
		if err != nil {
			return nil, err
		}
		labels, err := corpus.LoadLabels("../../data/labels.jsonl")
		if err != nil {
			return nil, errStudyGateway
		}
		pool, err := corpus.Load(labels, "../../data/facts")
		if err != nil {
			return nil, errStudyGateway
		}
		for _, fixture := range fixtures {
			ruling, ok := pool.Get(fixture.Source.Ruling)
			if !ok || ruling.Date.IsZero() {
				return nil, errStudyGateway
			}
			for _, mode := range modes {
				facts, _, err := studyModeFacts(mode, fixture.Payload)
				if err != nil {
					return nil, err
				}
				for repeat := 0; repeat < 3; repeat++ {
					jobs = append(jobs, studyExecutionJob{CaseID: fixture.ID, Mode: mode, Repeat: repeat, Route: "general", Case: domain.Case{ID: fixture.ID, Facts: facts, Date: ruling.Date, Exclude: []string{fixture.Source.Ruling}}})
				}
			}
		}
	} else if population == "supplemental" && phase == "reserved" {
		rows, err := readStudySupplemental()
		if err != nil {
			return nil, err
		}
		ids, _, err := studyExecutionContract(root)
		if err != nil || len(ids) != len(rows) {
			return nil, errStudyGateway
		}
		for i, row := range rows {
			row := row
			if ids[i] != row.ID {
				return nil, errStudyGateway
			}
			for _, mode := range modes {
				for repeat := 0; repeat < 3; repeat++ {
					jobs = append(jobs, studyExecutionJob{CaseID: row.ID, Mode: mode, Repeat: repeat, Route: row.Route, Supplement: &row})
				}
			}
		}
	} else {
		return nil, errStudyGateway
	}
	return jobs, nil
}

func studyExecutionAnswer(p domain.Prediction, route, outcome string) map[string]any {
	regime := route
	if regime == "part102" {
		regime = "usmca"
	}
	if regime != "general" && regime != "textile" && regime != "pharma" && regime != "usmca" {
		regime = "specialist"
	}
	if p.Japan != nil {
		outcome = studySupplementOutcome(p)
	} else if p.Origin == "" {
		outcome = "abstained"
	}
	confidence := p.Confidence
	inScope := outcome == "answered"
	origin := p.Origin
	if !inScope {
		confidence = 0
		origin = ""
	}
	result := map[string]any{"outcome": outcome, "origin": origin, "confidence": confidence, "calibrated_confidence": p.CalibratedConfidence, "in_scope": inScope, "regime": regime, "triage_route": actualStudyTriage(p, regime, inScope).Route}
	if !inScope {
		result["triage_route"] = domain.RouteNeedsReview
	}
	return result
}

func studyExecutionAttach(profile *studyRuntimeProfile, journal *studyExecutionJournal) *studyExecutionLife {
	life := newStudyExecutionLife()
	profile.terminals.execution = life
	for _, gateway := range profile.terminals.byAlias {
		gateway.cfg.Capture = journal.Capture
		gateway.cfg.Coordinator = studyExecutionCoordinator{gateway.cfg.Coordinator, journal}
	}
	return life
}

func studyExecutionDispatch(t *testing.T, p *studyRuntimeProfile, job studyExecutionJob) (map[string]any, error) {
	if job.Supplement != nil {
		root, err := filepath.Abs("../../..")
		if err != nil {
			return nil, errStudyGateway
		}
		_, contractHash, err := studyExecutionContract(root)
		if err != nil {
			return nil, err
		}
		start := time.Now()
		result, err := dispatchStudySupplementalCellProfile(t, p, *job.Supplement, job.Mode, job.Repeat)
		result.AdapterID, result.ContractSHA, result.ApplicationLatencyMS = studySupplementAdapterID, contractHash, time.Since(start).Milliseconds()
		answer := studyExecutionAnswer(result.Prediction, job.Route, result.Outcome)
		answer["compatibility"] = result
		answer["sinks"] = map[string]any{"model_mcp": result.ModelMCP, "model_api": result.API}
		return answer, err
	}
	retr, err := studyProductionIndex("general")
	if err != nil {
		return nil, err
	}
	result, err := runStudyUtilityCellProfile(t, p, job.Mode, job.Repeat, job.Case, retr)
	answer := studyExecutionAnswer(result.Prediction, "general", "answered")
	answer["sinks"] = map[string]any{"model_api": result.ModelAPI, "model_mcp": result.ModelMCP, "stored_case": result.SavedCase}
	return answer, err
}

func studyExecuteCells(t *testing.T, p *studyRuntimeProfile, journal *studyExecutionJournal, jobs []studyExecutionJob, admission map[string]any, dispatch func(*testing.T, *studyRuntimeProfile, studyExecutionJob) (map[string]any, error)) {
	life := studyExecutionAttach(p, journal)
	defer life.StopAll()
	var slots = make(chan struct{}, 4)
	t.Run("fixed-grid", func(t *testing.T) {
		for _, job := range jobs {
			job := job
			t.Run(job.CaseID+"_"+job.Mode+"_"+strconv.Itoa(job.Repeat), func(t *testing.T) {
				t.Parallel()
				slots <- struct{}{}
				defer func() { <-slots }()
				cell := job.CaseID + "/" + job.Mode + "/" + strconv.Itoa(job.Repeat)
				start := time.Now()
				var answer map[string]any
				dispatchErr := errStudyGateway
				executed := false
				defer func() {
					if life.StopCell(cell) {
						journal.Halt("asynchronous_flight_unfinished")
						dispatchErr = errStudyGateway
					}
					if t.Failed() {
						journal.Halt("adapter_failed")
						dispatchErr = errStudyGateway
					}
					row := studyExecutionReceipt(job.CaseID, job.Mode, job.Repeat, answer, journal.Rows(cell), dispatchErr, time.Since(start).Milliseconds())
					row["executed"] = executed
					row["evidence_kind"] = admission["evidence_kind"]
					row["study_binding"] = admission["study_binding"]
					if !executed {
						row["outcome"] = "blocked"
						row["execution_error"] = "unexecuted_after_halt"
					}
					if t.Skipped() {
						row["outcome"] = "blocked"
						row["error_class"] = "unsafe_or_unreadable_media"
					}
					if err := journal.Append("cells.partial.jsonl", row); err != nil {
						journal.Halt("artifact_write_failed")
					}
				}()
				if journal.Reason() != "" {
					return
				}
				executed = true
				answer, dispatchErr = dispatch(t, p, job)
				p.terminals.mu.Lock()
				halted := p.terminals.halted
				p.terminals.mu.Unlock()
				if halted {
					journal.Halt("gateway_integrity_halt")
				}
			})
		}
	})
}

func studyExecutionTransport(t *testing.T, journal *studyExecutionJournal, root, phase string) {
	rows, err := studyExecutionFixtures(root, phase, "transport")
	if err != nil {
		journal.Halt("source_changed")
		return
	}
	for _, mode := range []string{"automatic_tokenization", "stronger_minimization"} {
		for _, fixture := range rows {
			fixture := fixture
			t.Run("transport_"+mode+"_"+fixture.ID, func(t *testing.T) {
				if journal.Reason() != "" {
					return
				}
				facts, _, err := studyModeFacts(mode, fixture.Payload)
				if err != nil {
					journal.Halt("adapter_failed")
					return
				}
				// The full fixture is decoded only after phase admission; labels never reach a model.
				name := "transport-" + phase + ".jsonl"
				raw, err := studyExecutionRead(filepath.Join(root, "eval/privacy/fixtures", name), 32<<20)
				if err != nil {
					journal.Halt("source_changed")
					return
				}
				var surface string
				s := bufio.NewScanner(bytes.NewReader(raw))
				s.Buffer(make([]byte, 4096), 1<<20)
				for s.Scan() {
					var row struct{ ID, Surface string }
					if json.Unmarshal(s.Bytes(), &row) == nil && row.ID == fixture.ID {
						surface = row.Surface
						break
					}
				}
				if surface == "" {
					journal.Halt("source_changed")
					return
				}
				result := captureStudyCase(t, studyFixture{ID: fixture.ID, Split: phase, Kind: "transport", Surface: surface, Payload: facts})
				if journal.Append("transport-captures.jsonl", map[string]any{"mode": mode, "capture": result}) != nil {
					journal.Halt("artifact_write_failed")
				}
			})
		}
	}
}

func TestPrivacyStudyExecute(t *testing.T) {
	manifestPath := os.Getenv("UNDE_PRIVACY_EXECUTION_MANIFEST")
	if manifestPath == "" {
		t.Skip("explicit source-bound study execution only")
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal("study repository unavailable")
	}
	manifest, err := studyExecutionRead(manifestPath, 1<<20)
	if err != nil {
		t.Fatal("study manifest refused")
	}
	dir := os.Getenv("UNDE_PRIVACY_EXECUTION_DIR")
	journal, err := newStudyExecutionJournal(dir)
	if err != nil {
		t.Fatal("exclusive private study journal unavailable")
	}
	defer journal.Close()
	var population = os.Getenv("UNDE_PRIVACY_EXECUTION_POPULATION")
	var header map[string]any
	if json.Unmarshal(manifest, &header) != nil {
		t.Fatal("study manifest invalid")
	}
	profile, public, err := newStudyAdmittedRuntime(context.Background(), root, manifest, journal.Capture)
	if err != nil {
		_ = journal.Write("execution.json", map[string]any{"execution_status": "ABORTED_AUTHORIZATION", "execution_eligible": false})
		t.Fatal("study admission refused")
	}
	var admission map[string]any
	if json.Unmarshal(public, &admission) != nil {
		t.Fatal("study public admission invalid")
	}
	if journal.Write("admission.json", admission) != nil {
		t.Fatal("study admission artifact unavailable")
	}
	phase, ok := admission["phase"].(string)
	if !ok || header["phase"] != phase {
		t.Fatal("study phase refused")
	}
	jobs, err := studyExecutionPlan(root, phase, population)
	if err != nil {
		t.Fatal("frozen study plan unavailable")
	}
	expected := 540
	if phase == "reserved" {
		expected = 2160
	}
	if population == "supplemental" {
		expected = 162
	}
	if len(jobs) != expected {
		t.Fatal("study grid count refused")
	}
	if journal.Write("plan.json", map[string]any{"phase": phase, "population": population, "jobs": jobs, "raw_call_bounds": profile.bounds}) != nil {
		t.Fatal("private fixed plan unavailable")
	}
	if population == "utility" {
		studyExecutionTransport(t, journal, root, phase)
	}
	admission["evidence_kind"] = "gateway_model_receipt"
	studyExecuteCells(t, profile, journal, jobs, admission, studyExecutionDispatch)
	profile.terminals.execution.StopAll()
	status := "COMPLETE"
	eligible := journal.Reason() == "" && !t.Failed() && profile.terminals.execution.LateCalls() == 0
	if !eligible {
		status = "ABORTED_EXECUTION"
	}
	if journal.Write("execution.json", map[string]any{"execution_status": status, "execution_eligible": eligible, "evidence_kind": "gateway_model_receipt", "phase": phase, "population": population, "run_id": admission["run_id"], "admission_sha256": admission["admission_sha256"], "study_binding": admission["study_binding"], "config": admission["config"], "planned_cells": len(jobs), "halt_reason": journal.Reason(), "model_sends_quiesced": true}) != nil {
		t.Fatal("study completion artifact unavailable")
	}
}
