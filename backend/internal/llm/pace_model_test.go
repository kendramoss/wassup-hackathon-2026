package llm

import (
	"context"
	"testing"
	"time"
)

// #1345: an overloaded model does not slow calls to another model.
func TestPaceOverloadedModelDoesNotPaceAnother(t *testing.T) {
	fake := &Fake{Respond: func(r Request) (Response, error) {
		if r.Model == "a" {
			return Response{}, &APIError{Provider: "vertex", StatusCode: 429}
		}
		return Response{Text: "ok"}, nil
	}}
	g := NewGate(4, time.Minute)
	m := WithPace(fake, time.Second, g)
	_, _ = m.Generate(context.Background(), Request{Model: "a"})
	if !g.CoolingModel("a") {
		t.Fatal("a 429 should cool model a")
	}
	if g.CoolingModel("b") {
		t.Fatal("model b cools after model a's overload")
	}
	t0 := time.Now()
	for range 3 {
		if _, err := m.Generate(context.Background(), Request{Model: "b"}); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(t0); d > 200*time.Millisecond {
		t.Errorf("model b was paced by model a's cool-down: %s", d)
	}
}

// #1345: each model has its own slots, so a model holding all of its slots
// does not block another model.
func TestPaceSlotsArePerModel(t *testing.T) {
	hold := make(chan struct{})
	fake := &Fake{Respond: func(r Request) (Response, error) {
		if r.Model == "a" {
			<-hold
		}
		return Response{Text: "ok"}, nil
	}}
	m := WithPace(fake, 0, NewGate(1, time.Minute))
	go func() { _, _ = m.Generate(context.Background(), Request{Model: "a"}) }()
	time.Sleep(20 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := m.Generate(ctx, Request{Model: "b"}); err != nil {
		t.Fatalf("model b waited behind model a's slot: %v", err)
	}
	close(hold)
}

// #1345: a deadline, a 5xx other than 503, or a transport failure is
// slowness, not overload, and does not start the cool-down. A 503 does.
func TestPaceCoolsOnlyOnOverload(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		cool bool
	}{
		{"deadline", context.DeadlineExceeded, false},
		{"unavailable transport", ErrUnavailable, false},
		{"500", &APIError{Provider: "vertex", StatusCode: 500}, false},
		{"504", &APIError{Provider: "vertex", StatusCode: 504}, false},
		{"429", &APIError{Provider: "vertex", StatusCode: 429}, true},
		{"503", &APIError{Provider: "vertex", StatusCode: 503}, true},
	} {
		g := NewGate(2, time.Minute)
		err := tc.err
		_, _ = WithPace(&Fake{Respond: func(Request) (Response, error) { return Response{}, err }}, time.Second, g).
			Generate(context.Background(), Request{Model: "m"})
		if g.Cooling() != tc.cool {
			t.Errorf("%s: cooling = %v, want %v", tc.name, g.Cooling(), tc.cool)
		}
	}
}

// The background cap leaves one slot on every model's gate.
func TestBackgroundCapIsPerModel(t *testing.T) {
	g := NewGate(2, time.Minute)
	bg := Background(context.Background())
	for _, id := range []string{"a", "b"} {
		mg := g.model(id)
		r, err := mg.enter(bg, 0)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(bg, 10*time.Millisecond)
		if _, err := mg.enter(ctx, 0); err == nil {
			t.Fatalf("model %s: a second background call took the last slot", id)
		}
		cancel()
		r2, err := mg.enter(context.Background(), 0)
		if err != nil {
			t.Fatalf("model %s: interactive call found no free slot: %v", id, err)
		}
		r2()
		r()
	}
}
