package llm

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// WithAttemptTimeout bounds each call to m by d, whatever its client's own
// timeout. A call cut off by d (not by the caller's context) fails with
// ErrUnavailable and context.DeadlineExceeded, so WithRetry repeats it and
// WithFallback may answer it. A non-positive d leaves m unchanged.
func WithAttemptTimeout(m Model, d time.Duration) Model {
	if d <= 0 {
		return m
	}
	return &attemptTimeout{next: m, d: d}
}

type attemptTimeout struct {
	next Model
	d    time.Duration
}

func (a *attemptTimeout) Provider() string { return a.next.Provider() }

func (a *attemptTimeout) Generate(ctx context.Context, req Request) (Response, error) {
	actx, cancel := context.WithTimeout(ctx, a.d)
	defer cancel()
	resp, err := a.next.Generate(actx, req)
	if err != nil && ctx.Err() == nil && errors.Is(actx.Err(), context.DeadlineExceeded) {
		return Response{}, fmt.Errorf("llm: attempt over %s: %w: %w", a.d, ErrUnavailable, context.DeadlineExceeded)
	}
	return resp, err
}
