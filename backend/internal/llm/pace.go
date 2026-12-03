package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Gate is the process-wide limit for WithPace. Engine, fallback, verifier
// and router clients share one Gate, but each model id gets its own in-flight
// slots and cool-down, so an overloaded model does not slow calls to another
// (#1345). Normally a model's gate only caps how many of its calls are in
// flight at once. After a call fails because the provider is overloaded (429
// or 503), it spaces that model's call starts by the gap for a cool-down, then
// goes back to full speed (D78, D79).
type Gate struct {
	maxInFlight int
	cool        time.Duration

	mu     sync.Mutex
	models map[string]*modelGate
}

// modelGate is one model's slots and cool-down state.
type modelGate struct {
	slots chan struct{} // nil = no in-flight cap
	// background caps calls marked with Background one below slots, so a
	// plan search never holds every slot and a check always has one free
	// (#1212). nil when the cap is under two.
	// Owners share it fairly (BackgroundFor, #1345).
	background *fairSlots
	cool       time.Duration

	mu        sync.Mutex
	coolUntil time.Time
	next      time.Time // earliest start for the next call while cooling
}

// NewGate returns a gate with at most maxInFlight calls at once per model
// (0 = no cap) and a cool-down of cool after an overload.
func NewGate(maxInFlight int, cool time.Duration) *Gate {
	return &Gate{maxInFlight: maxInFlight, cool: cool, models: map[string]*modelGate{}}
}

// model returns the gate state for model id, creating it on first use.
func (g *Gate) model(id string) *modelGate {
	g.mu.Lock()
	defer g.mu.Unlock()
	m := g.models[id]
	if m == nil {
		m = &modelGate{cool: g.cool}
		if g.maxInFlight > 0 {
			m.slots = make(chan struct{}, g.maxInFlight)
		}
		if g.maxInFlight > 1 {
			m.background = newFairSlots(g.maxInFlight - 1)
		}
		g.models[id] = m
	}
	return m
}

type backgroundKey struct{}

// Background marks ctx's model calls as background work, such as a plan
// search's many moves: they leave one gate slot for other calls.
func Background(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundKey{}, true)
}

func isBackground(ctx context.Context) bool {
	b, _ := ctx.Value(backgroundKey{}).(bool)
	return b
}

// WithPace sends calls through gate. gap is the spacing between call starts
// while the gate is cooling down after an overload. A gate with no in-flight
// cap and gap <= 0 leaves m unchanged, so tests and local fake runs stay
// instant.
func WithPace(m Model, gap time.Duration, gate *Gate) Model {
	if m == nil || gate == nil || (gate.maxInFlight <= 0 && gap <= 0) {
		return m
	}
	return &paced{next: m, gap: gap, gate: gate}
}

type paced struct {
	next Model
	gap  time.Duration
	gate *Gate
}

func (p *paced) Provider() string { return p.next.Provider() }

func (p *paced) Generate(ctx context.Context, req Request) (Response, error) {
	g := p.gate.model(req.Model)
	t0 := time.Now()
	release, err := g.enter(ctx, p.gap)
	addGateWait(ctx, time.Since(t0))
	if err != nil {
		return Response{}, fmt.Errorf("llm: pace: %w", err)
	}
	resp, err := p.next.Generate(ctx, req)
	release()
	if err != nil && overloaded(ctx, err) {
		g.overload()
	}
	return resp, err
}

// overloaded reports whether err says the provider is out of capacity (429
// resource exhausted, 503 unavailable). A bad request, the caller giving up,
// a deadline or a transport failure is not an overload: a slow answer is
// not a reason to space every later call (#1345).
func overloaded(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.StatusCode == http.StatusTooManyRequests || apiErr.StatusCode == http.StatusServiceUnavailable
}

func (g *modelGate) overload() {
	g.mu.Lock()
	g.coolUntil = time.Now().Add(g.cool)
	g.mu.Unlock()
}

// Cooling reports whether any model's gate is spacing calls after an
// overload.
func (g *Gate) Cooling() bool {
	g.mu.Lock()
	models := make([]*modelGate, 0, len(g.models))
	for _, m := range g.models {
		models = append(models, m)
	}
	g.mu.Unlock()
	for _, m := range models {
		if m.cooling() {
			return true
		}
	}
	return false
}

// CoolingModel reports whether model id's gate is spacing calls after an
// overload.
func (g *Gate) CoolingModel(id string) bool {
	return g.model(id).cooling()
}

func (g *modelGate) cooling() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return time.Now().Before(g.coolUntil)
}

// enter takes an in-flight slot and, while cooling, waits for this call's
// start time (call starts gap apart). Waiting is cancellable: a caller whose
// request ended does not sit through the rest of the queue.
func (g *modelGate) enter(ctx context.Context, gap time.Duration) (func(), error) {
	bg := g.background != nil && isBackground(ctx)
	owner := backgroundOwner(ctx)
	if bg {
		if err := g.background.acquire(ctx, owner); err != nil {
			return nil, err
		}
	}
	if g.slots != nil {
		select {
		case g.slots <- struct{}{}:
		case <-ctx.Done():
			if bg {
				g.background.release(owner)
			}
			return nil, ctx.Err()
		}
	}
	release := func() {
		if g.slots != nil {
			<-g.slots
		}
		if bg {
			g.background.release(owner)
		}
	}
	if gap > 0 {
		g.mu.Lock()
		now := time.Now()
		var wait time.Duration
		if now.Before(g.coolUntil) {
			start := now
			if g.next.After(start) {
				start = g.next
			}
			g.next = start.Add(gap)
			wait = start.Sub(now)
		}
		g.mu.Unlock()
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				release()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return release, nil
}
