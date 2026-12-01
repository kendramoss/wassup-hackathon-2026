package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const studySecretStderr = "secret-stderr-token /private/operational/path host.internal KEY=sk-test-secret"

type studyWrappedProgramme struct {
	helper, id, hash, ledger, dir string
}

// wrappedProgramme runs the real atomic coordinator against a synthetic ledger
// through a per-operation behaviour wrapper. Modes are selected by files so the
// test, not wall-clock sleeps, controls scheduling.
func wrappedProgramme(t *testing.T) studyWrappedProgramme {
	t.Helper()
	real, id, hash, ledger := temporaryProgramme(t, true)
	module, err := filepath.Abs("../../../eval/privacy/programme_budget.py")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "wrap")
	script := fmt.Sprintf(`#!/bin/sh
D=%q
op="$1"
echo "$op" >> "$D/calls"
m=""
[ -f "$D/mode.$op" ] && m=$(cat "$D/mode.$op")
case "$m" in
refuse) echo %q >&2; exit 2;;
garbage) echo "not json"; exit 0;;
huge) head -c 70000 /dev/zero | tr '\0' x; exit 0;;
signal) kill -9 $$;;
hang) : > "$D/started"; while [ ! -f "$D/go" ]; do sleep 0.02; done; exec %q "$@";;
lose_once)
  if [ ! -f "$D/lost" ]; then
    : > "$D/lost"
    python3 -I -c 'import sys,json;sys.path.insert(0,sys.argv[1]);import programme_budget as p;r=json.loads(sys.stdin.read());p.ProgrammeLedger(sys.argv[2],_caller_pid=int(sys.argv[3])).settle(r["reservation_id"],r["actual_usd"])' %q %q "$PPID"
    echo %q >&2
    exit 1
  fi
  exec %q "$@";;
*) exec %q "$@";;
esac
`, dir, studySecretStderr, real, filepath.Dir(module), ledger, studySecretStderr, real, real)
	if err = os.WriteFile(wrapper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return studyWrappedProgramme{wrapper, id, hash, ledger, dir}
}
func (w studyWrappedProgramme) mode(t *testing.T, op, mode string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(w.dir, "mode."+op), []byte(mode), 0600); err != nil {
		t.Fatal(err)
	}
}
func (w studyWrappedProgramme) calls(op string) int {
	raw, _ := os.ReadFile(filepath.Join(w.dir, "calls"))
	n := 0
	for _, line := range strings.Fields(string(raw)) {
		if line == op {
			n++
		}
	}
	return n
}
func (w studyWrappedProgramme) ledgerLines(t *testing.T) int {
	t.Helper()
	raw, err := os.ReadFile(w.ledger)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(raw), "\n")
}
func (w studyWrappedProgramme) waitFile(t *testing.T, name string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(w.dir, name)); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("helper barrier never reached")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func (w studyWrappedProgramme) release(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(w.dir, "go"), nil, 0600); err != nil {
		t.Fatal(err)
	}
}

func reservedSent(t *testing.T, p *studyProgrammeHelper, id string) studyReservation {
	t.Helper()
	r, err := p.Reserve(context.Background(), studyReserveRequest{ID: id, CellID: "U-D-cleanup/original/0", WorstNanos: 500_000_000})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.MarkSent(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	return r
}

// The helper starts uncontended and is held at a barrier until the caller's
// cleanup deadline has already passed. The helper's own execution allowance
// must not be the caller's already-spent deadline.
func TestStudySettleHelperBudgetIsNotTheCallersSpentDeadline(t *testing.T) {
	w := wrappedProgramme(t)
	p, err := newStudyProgrammeHelper(w.helper, w.id, w.hash, "cleanup-starvation")
	if err != nil {
		t.Fatal(err)
	}
	r := reservedSent(t, p, "attempt_starved")
	w.mode(t, "settle", "hang")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.Settle(ctx, r, 7_000_000) }()
	w.waitFile(t, "started")
	<-ctx.Done()
	w.release(t)
	if err = <-done; err != nil {
		t.Fatalf("settle lost its helper budget to the caller deadline: %v", err)
	}
	if w.ledgerLines(t) != 2 {
		t.Fatal("settlement not booked exactly once")
	}
}

func TestStudySettleUncontendedAndCleanupBudgetsAreOrdered(t *testing.T) {
	w := wrappedProgramme(t)
	p, err := newStudyProgrammeHelper(w.helper, w.id, w.hash, "cleanup-baseline")
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Settle(context.Background(), reservedSent(t, p, "attempt_ok"), 7_000_000); err != nil {
		t.Fatal(err)
	}
	if studyCleanupTotal < studyHelperWaitBudget+2*studyHelperExecBudget {
		t.Fatal("cleanup total cannot hold the wait, an execution and the retry")
	}
	if _, ok := p.settlementTrace("attempt_ok"); ok {
		t.Fatal("clean settle recorded a diagnostic")
	}
}

func TestStudyQueuedSettleWaitIsBoundedAndTouchesNothing(t *testing.T) {
	w := wrappedProgramme(t)
	p, err := newStudyProgrammeHelper(w.helper, w.id, w.hash, "cleanup-wait")
	if err != nil {
		t.Fatal(err)
	}
	r := reservedSent(t, p, "attempt_queued")
	before := w.calls("settle")
	p.lock <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err = p.Settle(ctx, r, 7_000_000)
	var f *studyHelperFailure
	if !errors.As(err, &f) || f.Class != studyFailWaitDeadline || f.Attempts != 0 || w.calls("settle") != before {
		t.Fatalf("queued settle not a bounded wait failure: %v", err)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if err = p.Settle(canceled, r, 7_000_000); !errors.As(err, &f) || f.Class != studyFailWaitCanceled {
		t.Fatalf("cancel while queued not classified: %v", err)
	}
	<-p.lock
	if err = p.Settle(canceled, r, 7_000_000); err != nil {
		t.Fatalf("financial cleanup must not be cancelled once it owns the slot: %v", err)
	}
	if !errors.Is(f, errStudyCoordinatorUnavailable) {
		t.Fatal("typed failure no longer satisfies the coordinator-unavailable contract")
	}
}

func TestStudyReserveCancelledNeverSpawnsHelper(t *testing.T) {
	w := wrappedProgramme(t)
	p, err := newStudyProgrammeHelper(w.helper, w.id, w.hash, "cleanup-cancel")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = p.Reserve(ctx, studyReserveRequest{ID: "attempt_c", CellID: "U-D-cleanup/original/0", WorstNanos: 1_000_000})
	var f *studyHelperFailure
	if !errors.As(err, &f) || f.Class != studyFailExecCanceled || w.calls("reserve") != 0 {
		t.Fatalf("canceled reserve reached the helper: %v", err)
	}
}

func TestStudyHelperFailureClassesAreClosedAndSecretFree(t *testing.T) {
	cases := []struct {
		mode, class string
		code        int
		retried     bool
	}{
		{"refuse", studyFailExit, 2, true},
		{"signal", studyFailSignal, -1, true},
		{"garbage", studyFailInvalidJSON, 0, false},
		{"huge", studyFailOversize, 0, false},
		{"hang", studyFailExecDeadline, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			w := wrappedProgramme(t)
			p, err := newStudyProgrammeHelper(w.helper, w.id, w.hash, "cleanup-class")
			if err != nil {
				t.Fatal(err)
			}
			// Only the hang case needs a short budget; the others must not trip it
			// on a slow runner.
			p.execBudget = 5 * time.Second
			if tc.mode == "hang" {
				p.execBudget = 300 * time.Millisecond
			}
			r := reservedSent(t, p, "attempt_f")
			w.mode(t, "settle", tc.mode)
			err = p.Settle(context.Background(), r, 7_000_000)
			var f *studyHelperFailure
			if !errors.As(err, &f) || f.Class != tc.class || f.ExitCode != tc.code || f.Operation != "settle" {
				t.Fatalf("class %v exit %v: %v", tc.class, tc.code, err)
			}
			wantCalls := 1
			if tc.retried {
				wantCalls = 2
			}
			if w.calls("settle") != wantCalls || f.Attempts != wantCalls {
				t.Fatalf("settle ran %d times (trace %d), want %d", w.calls("settle"), f.Attempts, wantCalls)
			}
			raw, _ := json.Marshal(f.studyHelperTrace)
			var fields map[string]any
			_ = json.Unmarshal(raw, &fields)
			allowed := map[string]bool{"operation": true, "class": true, "first_class": true, "exit_code": true, "wait_ms": true, "exec_ms": true, "attempts": true}
			for k, v := range fields {
				if !allowed[k] {
					t.Fatalf("unlisted diagnostic field %q", k)
				}
				if str, ok := v.(string); ok && strings.ContainsAny(str, "/ :=@") {
					t.Fatalf("free text in diagnostic field %q", k)
				}
			}
			for _, leak := range []string{"secret-stderr", "private", "host.internal", "sk-test", w.dir, w.helper} {
				if strings.Contains(string(raw), leak) || strings.Contains(err.Error(), leak) {
					t.Fatalf("diagnostic leaked %q", leak)
				}
			}
			status, e := p.call(context.Background(), "status", nil)
			if e != nil || status["reserved_usd"] != "0.5" {
				t.Fatalf("failed settle must leave the reservation held: %v %v", status, e)
			}
		})
	}
}

func TestStudySpawnFailureIsClassified(t *testing.T) {
	w := wrappedProgramme(t)
	p, err := newStudyProgrammeHelper(w.helper, w.id, w.hash, "cleanup-spawn")
	if err != nil {
		t.Fatal(err)
	}
	r := reservedSent(t, p, "attempt_spawn")
	p.helper = filepath.Join(w.dir, "missing-helper")
	var f *studyHelperFailure
	if err = p.Settle(context.Background(), r, 7_000_000); !errors.As(err, &f) || f.Class != studyFailSpawn || strings.Contains(err.Error(), w.dir) {
		t.Fatalf("spawn failure not classified safely: %v", err)
	}
}

func TestStudyGatewaySettleSucceedsOnceAfterCommitThenLostResponse(t *testing.T) {
	w := wrappedProgramme(t)
	p, err := newStudyProgrammeHelper(w.helper, w.id, w.hash, "cleanup-lost")
	if err != nil {
		t.Fatal(err)
	}
	w.mode(t, "settle", "lose_once")
	m, _, _ := gatewayFixture(t, func(rw http.ResponseWriter, r *http.Request) { answerGateway(rw) })
	m.cfg.Coordinator = p
	if _, err = m.Generate(studyCellContext(context.Background(), "U-D-fixture/original/0"), studyRequest()); err != nil {
		t.Fatalf("retry after lost response failed: %v", err)
	}
	a := (*m.captureForTest)[0]
	if a.Status == "error" || w.calls("settle") != 2 || w.ledgerLines(t) != 2 {
		t.Fatalf("lost-response settle double charged or failed: calls=%d lines=%d %+v", w.calls("settle"), w.ledgerLines(t), a)
	}
	if a.Settlement == nil || a.Settlement.Class != studyOKAfterRetry || a.Settlement.FirstClass != studyFailExit || a.Settlement.Attempts != 2 {
		t.Fatalf("retry not recorded in receipt: %+v", a.Settlement)
	}
	encoded, _ := json.Marshal(a)
	for _, leak := range []string{"secret-stderr", "private", "host.internal", "sk-test"} {
		if strings.Contains(string(encoded), leak) {
			t.Fatalf("receipt leaked %q", leak)
		}
	}
}

func TestStudyGatewayPermanentSettleFailureKeepsFullHoldAndLatches(t *testing.T) {
	w := wrappedProgramme(t)
	p, err := newStudyProgrammeHelper(w.helper, w.id, w.hash, "cleanup-permanent")
	if err != nil {
		t.Fatal(err)
	}
	w.mode(t, "settle", "refuse")
	m, _, _ := gatewayFixture(t, func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("X-Litellm-Response-Cost", "0.0001")
		answerGateway(rw)
	})
	m.cfg.Coordinator = p
	if _, err = m.Generate(studyCellContext(context.Background(), "U-D-fixture/original/0"), studyRequest()); err == nil {
		t.Fatal("permanent settle refusal accepted")
	}
	a := (*m.captureForTest)[0]
	if a.ErrorClass != "settlement_failed" || a.CostNanos != a.ReservedNanos || a.ChargeBasis != studyBasisReserveUncertain || !a.Sent {
		t.Fatalf("conservative accounting weakened: %+v", a)
	}
	if a.Settlement == nil || a.Settlement.Class != studyFailExit || a.Settlement.ExitCode != 2 || a.Settlement.Attempts != 2 {
		t.Fatalf("receipt diagnostic missing: %+v", a.Settlement)
	}
	if w.calls("settle") != 2 {
		t.Fatalf("settle retried %d times, want exactly one retry", w.calls("settle")-1)
	}
	if _, err = m.Generate(studyCellContext(context.Background(), "U-D-fixture/original/1"), studyRequest()); err == nil {
		t.Fatal("latch not retained after permanent failure")
	}
	status, e := p.call(context.Background(), "status", nil)
	if e != nil || status["reserved_usd"] == "0" {
		t.Fatalf("unsettled hold released: %v", status)
	}
}
