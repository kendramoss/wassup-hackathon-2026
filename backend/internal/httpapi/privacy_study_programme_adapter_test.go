package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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
	lock                                        chan struct{}
	waitBudget, execBudget                      time.Duration
	entries                                     map[string]studyProgrammeEntry
	traceMu                                     sync.Mutex
	traces                                      map[string]studyHelperTrace
}

// Stage budgets. The queue wait and each helper execution are bounded
// separately; the cleanup total covers the wait, one execution and the single
// Settle retry with slack, so a slow queue cannot consume an execution.
const (
	studyHelperWaitBudget = 30 * time.Second
	studyHelperExecBudget = 10 * time.Second
	studyCleanupTotal     = studyHelperWaitBudget + 2*studyHelperExecBudget + 10*time.Second
)

// Closed failure classes. No stderr, arguments, paths or payload are recorded.
const (
	studyFailWaitDeadline = "wait_deadline"
	studyFailWaitCanceled = "wait_canceled"
	studyFailSpawn        = "spawn_failed"
	studyFailExecDeadline = "exec_deadline"
	studyFailExecCanceled = "exec_canceled"
	studyFailExit         = "exit_nonzero"
	studyFailSignal       = "signaled"
	studyFailOversize     = "output_oversize"
	studyFailInvalidJSON  = "invalid_json"
	studyFailResponse     = "response_invalid"
	studyFailPrecondition = "local_precondition"
	studyOKAfterRetry     = "ok_after_retry"
)

// studyHelperTrace is the allowlisted, numeric-and-enum-only diagnostic that
// may reach a receipt.
type studyHelperTrace struct {
	Operation  string `json:"operation"`
	Class      string `json:"class"`
	FirstClass string `json:"first_class,omitempty"`
	ExitCode   int    `json:"exit_code"`
	WaitMS     int64  `json:"wait_ms"`
	ExecMS     int64  `json:"exec_ms"`
	Attempts   int    `json:"attempts"`
}
type studyHelperFailure struct{ studyHelperTrace }

func (f *studyHelperFailure) Error() string {
	return "privacy study: verified shared programme coordinator unavailable (" + f.Class + ")"
}
func (f *studyHelperFailure) Is(target error) bool { return target == errStudyCoordinatorUnavailable }

func studyFailure(operation, class string) *studyHelperFailure {
	return &studyHelperFailure{studyHelperTrace{Operation: operation, Class: class}}
}

var studyHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
var studyFinancialID = regexp.MustCompile(`^reservation_[0-9a-f]{32}$`)

func newStudyProgrammeHelper(helper, programmeID, hash, runID string) (*studyProgrammeHelper, error) {
	if helper == "" || !studyHash.MatchString(programmeID) || !studyHash.MatchString(hash) || runID == "" {
		return nil, errStudyCoordinatorUnavailable
	}
	c := &studyProgrammeHelper{helper: helper, programmeID: programmeID, coordinatorHash: hash, runID: runID, lock: make(chan struct{}, 1), waitBudget: studyHelperWaitBudget, execBudget: studyHelperExecBudget, entries: map[string]studyProgrammeEntry{}, traces: map[string]studyHelperTrace{}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, e := c.call(ctx, "status", nil)
	if e != nil || r["scope"] != "programme" || r["writer_protocol"] != "atomic-ceiling-reserve-settle-v1" || r["ceiling_usd"] != "1000" || r["programme_id"] != programmeID || r["coordinator_sha256"] != hash || r["calls_authorized"] != true {
		return nil, errStudyCoordinatorUnavailable
	}
	return c, nil
}
func (c *studyProgrammeHelper) call(ctx context.Context, operation string, body any) (map[string]any, error) {
	r, _, e := c.run(ctx, operation, body)
	return r, e
}

// run executes one helper process. The execution allowance starts here, after
// any queue wait, and the failure is reduced to a closed class plus numbers.
func (c *studyProgrammeHelper) run(ctx context.Context, operation string, body any) (map[string]any, studyHelperTrace, error) {
	trace := studyHelperTrace{Operation: operation, Attempts: 1}
	var input []byte
	if body != nil {
		var e error
		input, e = json.Marshal(body)
		if e != nil {
			trace.Class = studyFailPrecondition
			return nil, trace, &studyHelperFailure{trace}
		}
	}
	callCtx, cancel := context.WithTimeout(ctx, c.execBudget)
	defer cancel()
	cmd := exec.CommandContext(callCtx, c.helper, operation)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 2 * time.Second
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	started := time.Now()
	err := cmd.Run()
	trace.ExecMS = time.Since(started).Milliseconds()
	if err != nil {
		var exit *exec.ExitError
		switch {
		case errors.Is(callCtx.Err(), context.DeadlineExceeded):
			trace.Class = studyFailExecDeadline
		case callCtx.Err() != nil:
			trace.Class = studyFailExecCanceled
		case errors.As(err, &exit):
			trace.Class, trace.ExitCode = studyFailExit, exit.ExitCode()
			if trace.ExitCode < 0 {
				trace.Class = studyFailSignal
			}
		default:
			trace.Class = studyFailSpawn
		}
		return nil, trace, &studyHelperFailure{trace}
	}
	if stdout.Len() > 65536 {
		trace.Class = studyFailOversize
		return nil, trace, &studyHelperFailure{trace}
	}
	var result map[string]any
	if json.Unmarshal(stdout.Bytes(), &result) != nil {
		trace.Class = studyFailInvalidJSON
		return nil, trace, &studyHelperFailure{trace}
	}
	return result, trace, nil
}

// acquire waits for the single coordinator slot, honouring the caller context
// and the wait budget. A free slot is taken even when the context is spent.
func (c *studyProgrammeHelper) acquire(ctx context.Context, operation string) (time.Duration, error) {
	started := time.Now()
	select {
	case c.lock <- struct{}{}:
		return 0, nil
	default:
	}
	waitCtx, cancel := context.WithTimeout(ctx, c.waitBudget)
	defer cancel()
	select {
	case c.lock <- struct{}{}:
		return time.Since(started), nil
	case <-waitCtx.Done():
		f := studyFailure(operation, studyFailWaitDeadline)
		if errors.Is(ctx.Err(), context.Canceled) {
			f.Class = studyFailWaitCanceled
		}
		f.WaitMS = time.Since(started).Milliseconds()
		return 0, f
	}
}
func (c *studyProgrammeHelper) unlock() { <-c.lock }
func (c *studyProgrammeHelper) record(id string, t studyHelperTrace) {
	c.traceMu.Lock()
	c.traces[id] = t
	c.traceMu.Unlock()
}
func (c *studyProgrammeHelper) settlementTrace(id string) (studyHelperTrace, bool) {
	c.traceMu.Lock()
	defer c.traceMu.Unlock()
	t, ok := c.traces[id]
	return t, ok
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
	if _, e := c.acquire(ctx, "reserve"); e != nil {
		return studyReservation{}, e
	}
	defer c.unlock()
	if _, exists := c.entries[r.ID]; exists || r.ID == "" || r.WorstNanos <= 0 {
		return studyReservation{}, studyFailure("reserve", studyFailPrecondition)
	}
	response, e := c.call(ctx, "reserve", map[string]any{"worst_usd": studyUSDMoney(r.WorstNanos), "run_id": c.runID, "cell_id": r.CellID})
	if e != nil {
		return studyReservation{}, e
	}
	id, _ := response["reservation_id"].(string)
	amount, _ := response["worst_usd"].(string)
	worst, e := readinessbudget.ParseDecimalNanos(amount, 9)
	if !studyFinancialID.MatchString(id) || response["programme_id"] != c.programmeID || response["state"] != "reserved" || e != nil || worst != r.WorstNanos {
		return studyReservation{}, studyFailure("reserve", studyFailResponse)
	}
	c.entries[r.ID] = studyProgrammeEntry{ledgerID: id, worst: worst}
	return studyReservation{ID: r.ID, LedgerID: id, WorstNanos: worst}, nil
}
func (c *studyProgrammeHelper) MarkSent(ctx context.Context, r studyReservation) error {
	if _, e := c.acquire(ctx, "mark-sent"); e != nil {
		return e
	}
	defer c.unlock()
	entry, ok := c.entries[r.ID]
	if !ok || entry.worst != r.WorstNanos {
		return studyFailure("mark-sent", studyFailPrecondition)
	}
	response, err := c.call(ctx, "mark-sent", map[string]any{"reservation_id": entry.ledgerID})
	if err != nil {
		return err
	}
	if response["state"] != "sent" || response["reservation_id"] != entry.ledgerID {
		return studyFailure("mark-sent", studyFailResponse)
	}
	return nil
}

// studySettleRetryable names the failure classes after which a repeat of the
// identical Settle is safe: the helper's settle returns success for a
// reservation already settled at the same amount and owner, so a commit whose
// response was lost cannot be charged twice, and a refusal repeats unchanged.
func studySettleRetryable(class string) bool {
	switch class {
	case studyFailExecDeadline, studyFailSignal, studyFailExit, studyFailSpawn:
		return true
	}
	return false
}

// Settle, Incident and release are financial cleanup: the helper execution
// allowance is independent of the caller's cancellation and deadline.
func (c *studyProgrammeHelper) Settle(ctx context.Context, r studyReservation, actual int64) error {
	wait, e := c.acquire(ctx, "settle")
	if e != nil {
		c.record(r.ID, e.(*studyHelperFailure).studyHelperTrace)
		return e
	}
	defer c.unlock()
	trace := studyHelperTrace{Operation: "settle", WaitMS: wait.Milliseconds()}
	fail := func(class string) error {
		trace.Class = class
		c.record(r.ID, trace)
		return &studyHelperFailure{trace}
	}
	entry, exists := c.entries[r.ID]
	if !exists || entry.worst != r.WorstNanos || actual < 0 || actual > entry.worst {
		return fail(studyFailPrecondition)
	}
	cleanup := context.WithoutCancel(ctx)
	request := map[string]any{"reservation_id": entry.ledgerID, "actual_usd": studyUSDMoney(actual)}
	var response map[string]any
	for attempt := 1; ; attempt++ {
		resp, run, err := c.run(cleanup, "settle", request)
		trace.Attempts, trace.ExecMS = attempt, trace.ExecMS+run.ExecMS
		if err == nil {
			response = resp
			break
		}
		trace.ExitCode = run.ExitCode
		if attempt == 1 {
			trace.FirstClass = run.Class
		}
		if attempt == 2 || !studySettleRetryable(run.Class) {
			return fail(run.Class)
		}
	}
	amount, _ := response["actual_usd"].(string)
	got, e := readinessbudget.ParseDecimalNanos(amount, 9)
	if e != nil || got != actual || response["state"] != "settled" || response["reservation_id"] != entry.ledgerID {
		return fail(studyFailResponse)
	}
	if trace.Attempts > 1 {
		trace.Class = studyOKAfterRetry
		c.record(r.ID, trace)
	}
	return nil
}
func (c *studyProgrammeHelper) Incident(ctx context.Context, r studyReservation, actual int64, reason string) error {
	wait, e := c.acquire(ctx, "incident")
	if e != nil {
		c.record(r.ID, e.(*studyHelperFailure).studyHelperTrace)
		return e
	}
	defer c.unlock()
	trace := studyHelperTrace{Operation: "incident", WaitMS: wait.Milliseconds()}
	fail := func(class string) error {
		trace.Class = class
		c.record(r.ID, trace)
		return &studyHelperFailure{trace}
	}
	entry, exists := c.entries[r.ID]
	if !exists || entry.worst != r.WorstNanos || actual < entry.worst {
		return fail(studyFailPrecondition)
	}
	response, run, err := c.run(context.WithoutCancel(ctx), "incident", map[string]any{"reservation_id": entry.ledgerID, "actual_usd": studyUSDMoney(actual), "reason": reason})
	trace.Attempts, trace.ExecMS = 1, run.ExecMS
	if err != nil {
		trace.ExitCode = run.ExitCode
		return fail(run.Class)
	}
	amount, _ := response["actual_usd"].(string)
	got, err := readinessbudget.ParseDecimalNanos(amount, 9)
	if err != nil || got != actual || response["state"] != "incident" || response["halted"] != true || response["reservation_id"] != entry.ledgerID {
		return fail(studyFailResponse)
	}
	return nil
}
func (c *studyProgrammeHelper) releaseKnown(ctx context.Context, id string) error {
	if _, e := c.acquire(ctx, "release"); e != nil {
		return e
	}
	defer c.unlock()
	entry, ok := c.entries[id]
	if !ok {
		return errors.New("unknown owned financial reservation")
	}
	r, e := c.call(context.WithoutCancel(ctx), "release", map[string]any{"reservation_id": entry.ledgerID})
	if e != nil {
		return e
	}
	if r["state"] != "released" || r["reservation_id"] != entry.ledgerID {
		return studyFailure("release", studyFailResponse)
	}
	delete(c.entries, id)
	return nil
}
