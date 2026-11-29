package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"sync"
	"time"

	readinessbudget "github.com/kendramoss/wassup-hackathon-2026/backend/internal/readiness/budget"
)

type studyProgrammeEntry struct {
	ledgerID string
	worst    int64
}
type studyProgrammeHelper struct {
	helper, programmeID, coordinatorHash, runID string
	mu                                          sync.Mutex
	entries                                     map[string]studyProgrammeEntry
}

var studyHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
var studyFinancialID = regexp.MustCompile(`^reservation_[0-9a-f]{32}$`)

func newStudyProgrammeHelper(helper, programmeID, hash, runID string) (*studyProgrammeHelper, error) {
	if helper == "" || !studyHash.MatchString(programmeID) || !studyHash.MatchString(hash) || runID == "" {
		return nil, errStudyCoordinatorUnavailable
	}
	c := &studyProgrammeHelper{helper: helper, programmeID: programmeID, coordinatorHash: hash, runID: runID, entries: map[string]studyProgrammeEntry{}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, e := c.call(ctx, "status", nil)
	if e != nil || r["scope"] != "programme" || r["writer_protocol"] != "atomic-ceiling-reserve-settle-v1" || r["ceiling_usd"] != "1000" || r["programme_id"] != programmeID || r["coordinator_sha256"] != hash || r["calls_authorized"] != true {
		return nil, errStudyCoordinatorUnavailable
	}
	return c, nil
}
func (c *studyProgrammeHelper) call(ctx context.Context, operation string, body any) (map[string]any, error) {
	var input []byte
	if body != nil {
		var e error
		input, e = json.Marshal(body)
		if e != nil {
			return nil, errStudyCoordinatorUnavailable
		}
	}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(callCtx, c.helper, operation)
	cmd.Stdin = bytes.NewReader(input)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if cmd.Run() != nil || stdout.Len() > 65536 {
		return nil, errStudyCoordinatorUnavailable
	}
	var result map[string]any
	if json.Unmarshal(stdout.Bytes(), &result) != nil {
		return nil, errStudyCoordinatorUnavailable
	}
	return result, nil
}
func studyUSDMoney(n int64) string {
	whole, fraction := n/1_000_000_000, n%1_000_000_000
	b, _ := json.Marshal(whole)
	f := []byte("000000000")
	for i := 8; i >= 0; i-- {
		f[i] = byte('0' + fraction%10)
		fraction /= 10
	}
	return string(b) + "." + string(f)
}
func (c *studyProgrammeHelper) Reserve(ctx context.Context, r studyReserveRequest) (studyReservation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[r.ID]; exists || r.ID == "" || r.WorstNanos <= 0 {
		return studyReservation{}, errStudyCoordinatorUnavailable
	}
	response, e := c.call(ctx, "reserve", map[string]any{"worst_usd": studyUSDMoney(r.WorstNanos), "run_id": c.runID, "cell_id": r.CellID})
	if e != nil {
		return studyReservation{}, e
	}
	id, _ := response["reservation_id"].(string)
	amount, _ := response["worst_usd"].(string)
	worst, e := readinessbudget.ParseDecimalNanos(amount, 9)
	if !studyFinancialID.MatchString(id) || response["programme_id"] != c.programmeID || response["state"] != "reserved" || e != nil || worst != r.WorstNanos {
		return studyReservation{}, errStudyCoordinatorUnavailable
	}
	c.entries[r.ID] = studyProgrammeEntry{ledgerID: id, worst: worst}
	return studyReservation{ID: r.ID, LedgerID: id, WorstNanos: worst}, nil
}
func (c *studyProgrammeHelper) MarkSent(ctx context.Context, r studyReservation) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[r.ID]
	if !ok || entry.worst != r.WorstNanos {
		return errStudyCoordinatorUnavailable
	}
	response, err := c.call(ctx, "mark-sent", map[string]any{"reservation_id": entry.ledgerID})
	if err != nil || response["state"] != "sent" || response["reservation_id"] != entry.ledgerID {
		return errStudyCoordinatorUnavailable
	}
	return nil
}

func (c *studyProgrammeHelper) Settle(ctx context.Context, r studyReservation, actual int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, exists := c.entries[r.ID]
	if !exists || entry.worst != r.WorstNanos || actual < 0 || actual > entry.worst {
		return errStudyCoordinatorUnavailable
	}
	response, e := c.call(ctx, "settle", map[string]any{"reservation_id": entry.ledgerID, "actual_usd": studyUSDMoney(actual)})
	if e != nil {
		return e
	}
	amount, _ := response["actual_usd"].(string)
	got, e := readinessbudget.ParseDecimalNanos(amount, 9)
	if e != nil || got != actual || response["state"] != "settled" || response["reservation_id"] != entry.ledgerID {
		return errStudyCoordinatorUnavailable
	}
	return nil
}
func (c *studyProgrammeHelper) Incident(ctx context.Context, r studyReservation, actual int64, reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, exists := c.entries[r.ID]
	if !exists || entry.worst != r.WorstNanos || actual < entry.worst {
		return errStudyCoordinatorUnavailable
	}
	response, err := c.call(ctx, "incident", map[string]any{"reservation_id": entry.ledgerID, "actual_usd": studyUSDMoney(actual), "reason": reason})
	if err != nil {
		return err
	}
	amount, _ := response["actual_usd"].(string)
	got, err := readinessbudget.ParseDecimalNanos(amount, 9)
	if err != nil || got != actual || response["state"] != "incident" || response["halted"] != true || response["reservation_id"] != entry.ledgerID {
		return errStudyCoordinatorUnavailable
	}
	return nil
}
func (c *studyProgrammeHelper) releaseKnown(ctx context.Context, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[id]
	if !ok {
		return errors.New("unknown owned financial reservation")
	}
	r, e := c.call(ctx, "release", map[string]any{"reservation_id": entry.ledgerID})
	if e != nil {
		return e
	}
	if r["state"] != "released" || r["reservation_id"] != entry.ledgerID {
		return errStudyCoordinatorUnavailable
	}
	delete(c.entries, id)
	return nil
}
