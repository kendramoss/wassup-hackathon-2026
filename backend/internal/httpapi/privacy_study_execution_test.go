package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

func TestPrivacyExecutionJournalIsExclusivePrivateAndSynchronized(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	journal, err := newStudyExecutionJournal(dir)
	if err != nil {
		t.Fatal("journal constructor refused owned directory")
	}
	defer journal.Close()
	var workers sync.WaitGroup
	for i := 0; i < 40; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			a := studyWireAttempt{ID: studyUSDMoney(int64(i)), CellID: "synthetic/original/0", CostNanos: int64(i), Status: "error"}
			if journal.Capture(a) != nil {
				t.Error("capture refused")
			}
		}(i)
	}
	workers.Wait()
	rows := journal.Rows("synthetic/original/0")
	if len(rows) != 40 {
		t.Fatalf("lost captures: %d", len(rows))
	}
	file, err := os.Open(filepath.Join(dir, "attempts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	count := 0
	for scanner.Scan() {
		var a studyWireAttempt
		if json.Unmarshal(scanner.Bytes(), &a) != nil {
			t.Fatal("interleaved JSON record")
		}
		count++
	}
	if scanner.Err() != nil || count != 40 {
		t.Fatalf("journal count %d", count)
	}
	info, _ := file.Stat()
	if info.Mode().Perm() != 0600 {
		t.Fatal("journal mode")
	}
	if _, err := newStudyExecutionJournal(dir); err == nil {
		t.Fatal("existing journal overwritten")
	}
}

func TestPrivacyExecutionFailureKeepsAttemptsAndCost(t *testing.T) {
	rows := []studyWireAttempt{{ID: "attempt_one", Status: "answered", CostNanos: 1234567, CellID: "case/original/0"}}
	receipt := studyExecutionReceipt("case", "original", 0, nil, rows, errStudyGateway, 1)
	if receipt["outcome"] != "error" || receipt["origin"] != "" || receipt["cost_usd"] != json.Number("0.001234567") {
		t.Fatalf("lost paid-like evidence: %+v", receipt)
	}
	attempts, ok := receipt["attempts"].([]map[string]any)
	if !ok || len(attempts) != 1 || attempts[0]["attempt_id"] != "attempt_one" {
		t.Fatal("attempt ID lost")
	}
}

func TestPrivacyExecutionKeepsTypedJapanNonqualificationAsAnswered(t *testing.T) {
	var prediction domain.Prediction
	if json.Unmarshal([]byte(`{"confidence":0.7,"japan_preference":{"outcome":"does_not_qualify"}}`), &prediction) != nil {
		t.Fatal("typed fixture")
	}
	answer := studyExecutionAnswer(prediction, "japan", "answered")
	if answer["outcome"] != "answered" || answer["origin"] != "" {
		t.Fatal("nonqualification was turned into abstention or invented country")
	}
}

func TestPrivacyExecutionLifecycleCancelsAndRejectsLateSends(t *testing.T) {
	life := newStudyExecutionLife()
	ctx, done, err := life.Enter(context.Background(), "cell")
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan bool, 1)
	go func() { stopped <- life.StopCell("cell") }()
	<-ctx.Done()
	done()
	if !<-stopped {
		t.Fatal("active asynchronous call was not detected")
	}
	if _, _, err := life.Enter(context.Background(), "cell"); err == nil {
		t.Fatal("late send admitted")
	}
}

func TestPrivacyExecutionLogicalJournalCapacityIs64MiBForWholePlan(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	journal, err := newStudyExecutionJournal(dir)
	if err != nil {
		t.Fatal("journal constructor refused owned directory")
	}
	defer journal.Close()
	row := map[string]string{"p": string(bytesOf('x', 1<<20-64))}
	accepted := 0
	for ; accepted < 80; accepted++ {
		if journal.Append("cells.partial.jsonl", row) != nil {
			break
		}
	}
	info, err := os.Stat(filepath.Join(dir, "cells.partial.jsonl"))
	if err != nil || accepted < 40 || accepted > 66 || info.Size() <= 32<<20 || info.Size() > 64<<20 {
		t.Fatalf("whole logical journal capacity not between 32 and 64 MiB: rows=%d size=%d", accepted, info.Size())
	}
	if journal.halt != "artifact_write_failed" {
		t.Fatal("journal exhaustion did not abort the run")
	}
}

func bytesOf(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}
