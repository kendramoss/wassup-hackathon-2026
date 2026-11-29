package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func temporaryProgramme(t *testing.T, authorize bool) (string, string, string, string) {
	return temporaryProgrammeSpent(t, authorize, "900")
}
func temporaryProgrammeSpent(t *testing.T, authorize bool, spent string) (string, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	ledger := filepath.Join(dir, "spend.jsonl")
	helper := filepath.Join(dir, "helper")
	if err := os.WriteFile(ledger, []byte("{\"usd\":"+spent+",\"note\":\"synthetic prior spending\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	module, err := filepath.Abs("../../../eval/privacy/programme_budget.py")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	moduleHash := hex.EncodeToString(sum[:])
	body := fmt.Sprintf("#!/bin/sh\nexec python3 -I %q %q \"$@\"\n", module, ledger)
	if err = os.WriteFile(helper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(helper, "status").Output()
	if err != nil {
		t.Fatal("temporary programme status failed")
	}
	var status map[string]any
	if json.Unmarshal(out, &status) != nil {
		t.Fatal("temporary status invalid")
	}
	id := status["programme_id"].(string)
	if authorize {
		auth := map[string]any{"schema_version": 1, "calls_authorized": true, "programme_id": id, "ceiling_usd": "1000", "reviewed_coordinator_sha256": moduleHash, "review_receipt_sha256": hex.EncodeToString(make([]byte, 32))}
		data, _ := json.Marshal(auth)
		if err = os.WriteFile(ledger+".authorization.json", data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return helper, id, moduleHash, ledger
}

func TestPrivacyProgrammeBridgeUsesActualAtomicHelperBeforeWire(t *testing.T) {
	helper, id, moduleHash, ledger := temporaryProgramme(t, true)
	programme, err := newStudyProgrammeHelper(helper, id, moduleHash, "recording-run")
	if err != nil {
		t.Fatal(err)
	}
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { answerGateway(w) })
	m.cfg.Coordinator = programme
	if _, err = m.Generate(studyCellContext(context.Background(), "U-D-fixture/automatic_tokenization/0"), studyRequest()); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(helper, "status").Output()
	if err != nil {
		t.Fatal(err)
	}
	var status map[string]any
	_ = json.Unmarshal(out, &status)
	if status["reserved_usd"] != "0" || status["spent_usd"] == "900" {
		t.Fatalf("actual temporary reservation was not settled: %s", out)
	}
	rows, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	var last map[string]any
	lines := bytes.Split(bytes.TrimSpace(rows), []byte("\n"))
	if len(lines) != 2 {
		t.Fatal("programme settlement double charged or missing")
	}
	_ = json.Unmarshal(lines[1], &last)
	a := (*m.captureForTest)[0]
	if a.ProgrammeReservationID == "" || last["reservation_id"] != a.ProgrammeReservationID {
		t.Fatal("raw attempt is not linked to financial reservation")
	}
}

func TestPrivacyProgrammeBridgeCannotAcceptUnreviewedOrForeignScope(t *testing.T) {
	helper, id, hash, _ := temporaryProgramme(t, false)
	if _, err := newStudyProgrammeHelper(helper, id, hash, "recording-run"); err == nil {
		t.Fatal("review authorization missing but bridge enabled")
	}
	helper, id, hash, _ = temporaryProgramme(t, true)
	if _, err := newStudyProgrammeHelper(helper, id+"wrong", hash, "recording-run"); err == nil {
		t.Fatal("foreign programme accepted")
	}
	if _, err := newStudyProgrammeHelper(helper, id, hash+"wrong", "recording-run"); err == nil {
		t.Fatal("changed coordinator code accepted")
	}
}

func TestPrivacyProgrammeBridgeCapRefusalPrecedesHTTPRequest(t *testing.T) {
	helper, id, hash, _ := temporaryProgramme(t, true)
	programme, err := newStudyProgrammeHelper(helper, id, hash, "recording-run")
	if err != nil {
		t.Fatal(err)
	}
	hold, err := programme.Reserve(context.Background(), studyReserveRequest{ID: "hold_1", CellID: "hold", WorstNanos: 100_000_000_000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = programme.releaseKnown(context.Background(), hold.ID) })
	calls := 0
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls++; answerGateway(w) })
	m.cfg.Coordinator = programme
	if _, err = m.Generate(studyCellContext(context.Background(), "U-D-fixture/original/0"), studyRequest()); err == nil || calls != 0 {
		t.Fatal("programme budget refusal reached HTTP")
	}
}
