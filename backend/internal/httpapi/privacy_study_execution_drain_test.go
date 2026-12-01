package httpapi

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"testing"
)

type studyExecutionBlockingPlanner struct {
	started chan struct{}
	done    chan struct{}
}

func (p studyExecutionBlockingPlanner) Plan(ctx context.Context, _ planner.Request) (planner.Result, error) {
	close(p.started)
	defer close(p.done)
	<-ctx.Done()
	return planner.Result{}, ctx.Err()
}
func (p studyExecutionBlockingPlanner) PlanWithProgress(ctx context.Context, r planner.Request, _ func(planner.Event)) (planner.Result, error) {
	return p.Plan(ctx, r)
}
func TestPrivacyExecutionStopsActualPlannerOperationBeforeClosingCell(t *testing.T) {
	life := newStudyExecutionLife()
	inner := studyExecutionBlockingPlanner{make(chan struct{}), make(chan struct{})}
	wrapped := studyExecutionPlanner{inner: inner, life: life, cell: "synthetic/original/0"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _, _ = wrapped.Plan(ctx, planner.Request{}) }()
	<-inner.started
	if !life.StopCell("synthetic/original/0") {
		t.Fatal("detached planner operation was not registered or drained")
	}
	select {
	case <-inner.done:
	default:
		t.Fatal("ledger may close before planner returns")
	}
}
