package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"sync"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"golang.org/x/sys/unix"
)

type studyExecutionJournal struct {
	mu        sync.Mutex
	directory *os.File
	files     map[string]*os.File
	records   map[string][]studyWireAttempt
	ids       map[string]bool
	halt      string
	closed    bool
}

func newStudyExecutionJournal(path string) (*studyExecutionJournal, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errStudyGateway
	}
	directory := os.NewFile(uintptr(fd), "private study directory")
	info, err := directory.Stat()
	var owner unix.Stat_t
	ownerErr := unix.Fstat(fd, &owner)
	if err != nil || ownerErr != nil || int(owner.Uid) != os.Getuid() || info.Mode().Perm() != 0700 {
		directory.Close()
		return nil, errStudyGateway
	}
	j := &studyExecutionJournal{directory: directory, files: map[string]*os.File{}, records: map[string][]studyWireAttempt{}, ids: map[string]bool{}}
	for _, name := range []string{"attempts.jsonl", "reservations.jsonl", "cells.partial.jsonl", "transport-captures.jsonl"} {
		child, err := unix.Openat(fd, name, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_NOFOLLOW, 0600)
		if err != nil {
			j.Close()
			return nil, errStudyGateway
		}
		j.files[name] = os.NewFile(uintptr(child), name)
	}
	if directory.Sync() != nil {
		j.Close()
		return nil, errStudyGateway
	}
	return j, nil
}
func (j *studyExecutionJournal) appendLocked(name string, value any) error {
	if j.closed {
		return errStudyGateway
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return errStudyGateway
	}
	f := j.files[name]
	if f == nil {
		return errStudyGateway
	}
	limit := int64(64 << 20)
	if name == "cells.partial.jsonl" {
		limit = 32 << 20
	}
	info, err := f.Stat()
	if err != nil || info.Size()+int64(len(raw))+1 > limit {
		j.halt = "artifact_write_failed"
		return errStudyGateway
	}
	if _, err = f.Write(append(raw, '\n')); err != nil {
		j.halt = "artifact_write_failed"
		return errStudyGateway
	}
	if f.Sync() != nil {
		j.halt = "artifact_write_failed"
		return errStudyGateway
	}
	return nil
}
func (j *studyExecutionJournal) Append(name string, value any) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.appendLocked(name, value)
}
func (j *studyExecutionJournal) Capture(a studyWireAttempt) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.ids[a.ID] || a.ID == "" || a.CostNanos < 0 {
		return errStudyGateway
	}
	if err := j.appendLocked("attempts.jsonl", a); err != nil {
		return err
	}
	j.ids[a.ID] = true
	if a.ReportedCostNanos != nil {
		v := *a.ReportedCostNanos
		a.ReportedCostNanos = &v
	}
	j.records[a.CellID] = append(j.records[a.CellID], a)
	return nil
}
func (j *studyExecutionJournal) Rows(cell string) []studyWireAttempt {
	j.mu.Lock()
	defer j.mu.Unlock()
	rows := append([]studyWireAttempt(nil), j.records[cell]...)
	for i := range rows {
		if rows[i].ReportedCostNanos != nil {
			v := *rows[i].ReportedCostNanos
			rows[i].ReportedCostNanos = &v
		}
	}
	return rows
}
func (j *studyExecutionJournal) Halt(reason string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.halt == "" {
		j.halt = reason
	}
}
func (j *studyExecutionJournal) Reason() string { j.mu.Lock(); defer j.mu.Unlock(); return j.halt }
func (j *studyExecutionJournal) Write(name string, value any) error {
	if !regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`).MatchString(name) {
		return errStudyGateway
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return errStudyGateway
	}
	fd, err := unix.Openat(int(j.directory.Fd()), name, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return errStudyGateway
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	raw, err := json.Marshal(value)
	if err != nil {
		return errStudyGateway
	}
	if _, err = f.Write(append(raw, '\n')); err != nil {
		return errStudyGateway
	}
	if f.Sync() != nil || j.directory.Sync() != nil {
		return errStudyGateway
	}
	return nil
}
func (j *studyExecutionJournal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil
	}
	j.closed = true
	var result error
	for _, f := range j.files {
		if err := f.Sync(); err != nil {
			result = err
		}
		if err := f.Close(); err != nil {
			result = err
		}
	}
	if j.directory != nil {
		if err := j.directory.Close(); err != nil {
			result = err
		}
	}
	return result
}

type studyExecutionCoordinator struct {
	inner   studyProgrammeCoordinator
	journal *studyExecutionJournal
}

func (c studyExecutionCoordinator) Reserve(ctx context.Context, r studyReserveRequest) (studyReservation, error) {
	if c.journal.Reason() != "" {
		return studyReservation{}, errStudyCoordinatorUnavailable
	}
	reservation, err := c.inner.Reserve(ctx, r)
	if err != nil {
		c.journal.Halt("programme_admission_refused")
		_ = c.journal.Append("reservations.jsonl", map[string]any{"event": "reserve_refused", "id": r.ID, "cell_id": r.CellID, "error_class": "programme_admission_refused", "sent": false})
		return reservation, err
	}
	event := map[string]any{"event": "reserved", "id": r.ID, "cell_id": r.CellID, "programme_reservation_id": reservation.LedgerID, "reserved_nanos": reservation.WorstNanos}
	if c.journal.Append("reservations.jsonl", event) != nil {
		c.journal.Halt("artifact_write_failed")
		return reservation, errStudyCoordinatorUnavailable
	}
	return reservation, nil
}
func (c studyExecutionCoordinator) MarkSent(ctx context.Context, r studyReservation) error {
	if c.journal.Reason() != "" {
		return errStudyCoordinatorUnavailable
	}
	if c.inner.MarkSent(ctx, r) != nil {
		c.journal.Halt("programme_admission_refused")
		return errStudyCoordinatorUnavailable
	}
	if c.journal.Append("reservations.jsonl", map[string]any{"event": "sent", "id": r.ID, "programme_reservation_id": r.LedgerID}) != nil {
		c.journal.Halt("artifact_write_failed")
		return errStudyCoordinatorUnavailable
	}
	return nil
}
func (c studyExecutionCoordinator) Settle(ctx context.Context, r studyReservation, n int64) error {
	if err := c.inner.Settle(ctx, r, n); err != nil {
		c.journal.Halt("settlement_failed")
		return err
	}
	return nil
}
func (c studyExecutionCoordinator) Incident(ctx context.Context, r studyReservation, n int64, reason string) error {
	c.journal.Halt("financial_incident")
	return c.inner.Incident(ctx, r, n, reason)
}

type studyExecutionActive struct {
	cell   string
	cancel context.CancelFunc
}
type studyExecutionLife struct {
	mu        sync.Mutex
	next      uint64
	active    map[uint64]studyExecutionActive
	closed    map[string]bool
	allClosed bool
	changed   chan struct{}
	late      int
}

func newStudyExecutionLife() *studyExecutionLife {
	return &studyExecutionLife{active: map[uint64]studyExecutionActive{}, closed: map[string]bool{}, changed: make(chan struct{})}
}
func (l *studyExecutionLife) Enter(ctx context.Context, cell string) (context.Context, func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.allClosed || l.closed[cell] {
		l.late++
		return ctx, func() {}, errStudyGateway
	}
	child, cancel := context.WithCancel(ctx)
	l.next++
	id := l.next
	l.active[id] = studyExecutionActive{cell, cancel}
	var once sync.Once
	done := func() {
		once.Do(func() {
			cancel()
			l.mu.Lock()
			delete(l.active, id)
			close(l.changed)
			l.changed = make(chan struct{})
			l.mu.Unlock()
		})
	}
	return child, done, nil
}
func (l *studyExecutionLife) StopCell(cell string) bool {
	l.mu.Lock()
	l.closed[cell] = true
	busy := false
	for _, active := range l.active {
		if active.cell == cell {
			active.cancel()
			busy = true
		}
	}
	for {
		pending := false
		for _, active := range l.active {
			if active.cell == cell {
				pending = true
				break
			}
		}
		if !pending {
			break
		}
		changed := l.changed
		l.mu.Unlock()
		<-changed
		l.mu.Lock()
	}
	l.mu.Unlock()
	return busy
}
func (l *studyExecutionLife) LateCalls() int { l.mu.Lock(); defer l.mu.Unlock(); return l.late }

func (l *studyExecutionLife) StopAll() {
	l.mu.Lock()
	l.allClosed = true
	for _, a := range l.active {
		a.cancel()
	}
	for len(l.active) > 0 {
		changed := l.changed
		l.mu.Unlock()
		<-changed
		l.mu.Lock()
	}
	l.mu.Unlock()
}

type studyExecutionPlanner struct {
	inner Planner
	life  *studyExecutionLife
	cell  string
}

func (p studyExecutionPlanner) Plan(ctx context.Context, request planner.Request) (planner.Result, error) {
	child, done, err := p.life.Enter(ctx, p.cell)
	if err != nil {
		return planner.Result{}, err
	}
	defer done()
	return p.inner.Plan(child, request)
}
func (p studyExecutionPlanner) PlanWithProgress(ctx context.Context, request planner.Request, progress func(planner.Event)) (planner.Result, error) {
	child, done, err := p.life.Enter(ctx, p.cell)
	if err != nil {
		return planner.Result{}, err
	}
	defer done()
	return p.inner.PlanWithProgress(child, request, progress)
}
func (p studyExecutionPlanner) Estimate(ctx context.Context, request planner.Request) (planner.Estimate, error) {
	inner, ok := p.inner.(Estimator)
	if !ok {
		return planner.Estimate{}, errStudyGateway
	}
	return inner.Estimate(ctx, request)
}

func studyExecutionReceipt(id, mode string, repeat int, answer map[string]any, raw []studyWireAttempt, dispatchErr error, latency int64) map[string]any {
	var cost, wireLatency int64
	attempts := make([]map[string]any, 0, len(raw))
	answerID := ""
	for _, attempt := range raw {
		cost += attempt.CostNanos
		wireLatency += attempt.LatencyMS
		status := "error"
		if attempt.Status == "answered" {
			status = "answered"
			answerID = attempt.ID
		}
		attempts = append(attempts, map[string]any{"attempt_id": attempt.ID, "status": status, "cost_usd": json.Number(studyUSDMoney(attempt.CostNanos))})
	}
	row := map[string]any{"case_id": id, "mode": mode, "repeat": repeat, "outcome": "error", "origin": "", "confidence": 0, "in_scope": false, "triage_route": domain.RouteNeedsReview, "triage_contract": studyTriageContract, "regime": "general", "error_class": "transport_error", "cost_usd": json.Number(studyUSDMoney(cost)), "attempts": attempts, "latency_ms": latency, "raw_attempt_latency_ms": wireLatency, "cache_hit": false}
	if answer != nil {
		if compatibility, ok := answer["compatibility"].(studySupplementalResult); ok {
			compatibility.RawAttemptLatencyMS = wireLatency
			answer["compatibility"] = compatibility
			row["compatibility"] = compatibility
		}
		if sinks, ok := answer["sinks"]; ok {
			row["sinks"] = sinks
		}
	}
	if dispatchErr == nil && answer != nil {
		for key, value := range answer {
			row[key] = value
		}
		if row["outcome"] == "answered" && answerID != "" {
			row["answer_attempt_id"] = answerID
			row["error_class"] = "unspecified"
		} else if row["outcome"] == "answered" {
			row["outcome"] = "error"
			row["origin"] = ""
			row["confidence"] = 0
			row["in_scope"] = false
			row["triage_route"] = domain.RouteNeedsReview
		}
	}
	return row
}

func studyExecutionRead(path string, limit int64) ([]byte, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errStudyGateway
	}
	f := os.NewFile(uintptr(fd), "study input")
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() > limit {
		return nil, errStudyGateway
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errStudyGateway
	}
	return raw, nil
}
