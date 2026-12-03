package llm

import (
	"context"
	"testing"
	"time"
)

// #1212: a plan search's calls never hold every slot; a check started while
// they run gets the one left.
func TestBackgroundCallsLeaveOneSlot(t *testing.T) {
	hold := make(chan struct{})
	fake := &Fake{Respond: func(r Request) (Response, error) {
		if r.System == "plan" {
			<-hold
		}
		return Response{Text: "ok"}, nil
	}}
	m := WithPace(fake, 0, NewGate(3, time.Minute))
	bg := Background(context.Background())
	for range 2 {
		go func() { _, _ = m.Generate(bg, Request{Model: "m", System: "plan"}) }()
	}
	time.Sleep(20 * time.Millisecond)

	third := make(chan struct{})
	go func() {
		_, _ = m.Generate(bg, Request{Model: "m", System: "plan"})
		close(third)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := m.Generate(ctx, Request{Model: "m", System: "check"}); err != nil {
		t.Fatalf("a check waited behind the plan search: %v", err)
	}
	select {
	case <-third:
		t.Fatal("a third background call took the last slot")
	case <-time.After(20 * time.Millisecond):
	}
	close(hold)
	<-third
}

// A background call that gives up while waiting returns its place.
func TestBackgroundCancelReturnsItsPlace(t *testing.T) {
	g := NewGate(2, time.Minute).model("m")
	release, err := g.enter(context.Background(), 0) // an interactive call holds one slot
	if err != nil {
		t.Fatal(err)
	}
	r1, err := g.enter(Background(context.Background()), 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(Background(context.Background()), 10*time.Millisecond)
	defer cancel()
	if _, err := g.enter(ctx, 0); err == nil {
		t.Fatal("entered a full gate")
	}
	r1()
	release()
	r2, err := g.enter(Background(context.Background()), 0)
	if err != nil {
		t.Fatal(err)
	}
	r2()
	if g.background.used() != 0 || len(g.slots) != 0 {
		t.Fatalf("slots leaked: background %d, all %d", g.background.used(), len(g.slots))
	}
}
