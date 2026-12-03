package llm

import (
	"context"
	"testing"
	"time"
)

// A visitor alone may use every background slot (#1345).
func TestFairSlotsAloneUsesAll(t *testing.T) {
	g := NewGate(5, time.Minute).model("m") // 4 background slots
	a := BackgroundFor(context.Background(), "a")
	for i := range 4 {
		ctx, cancel := context.WithTimeout(a, time.Second)
		if _, err := g.enter(ctx, 0); err != nil {
			t.Fatalf("call %d of a lone visitor waited: %v", i+1, err)
		}
		cancel()
	}
}

// When a second visitor's search waits, the next free slot goes to it, not
// to the first visitor's queued moves; the first then waits until it is down
// to its share (#1345).
func TestFairSlotsSecondVisitorGetsTheNextSlot(t *testing.T) {
	g := NewGate(5, time.Minute).model("m") // 4 background slots
	a := BackgroundFor(context.Background(), "a")
	b := BackgroundFor(context.Background(), "b")
	var rel []func()
	for range 4 {
		r, err := g.enter(a, 0)
		if err != nil {
			t.Fatal(err)
		}
		rel = append(rel, r)
	}
	aNext := make(chan func(), 1)
	go func() {
		r, err := g.enter(a, 0)
		if err == nil {
			aNext <- r
		}
	}()
	bGot := make(chan func(), 1)
	go func() {
		r, err := g.enter(b, 0)
		if err == nil {
			bGot <- r
		}
	}()
	time.Sleep(20 * time.Millisecond) // both wait

	rel[0]() // a: 3 held
	var rb func()
	select {
	case rb = <-bGot:
	case r := <-aNext:
		r()
		t.Fatal("the first visitor took the freed slot while the second waited")
	case <-time.After(time.Second):
		t.Fatal("no one took the freed slot")
	}
	rel[1]() // a: 2 held, its share of 4 between two visitors
	select {
	case r := <-aNext:
		r()
		t.Fatal("the first visitor went over its share")
	case <-time.After(20 * time.Millisecond):
	}
	rel[2]() // a: 1 held, under its share
	select {
	case r := <-aNext:
		r()
	case <-time.After(time.Second):
		t.Fatal("the first visitor stayed blocked under its share")
	}
	rb()
	rel[3]()
	if g.background.used() != 0 || len(g.slots) != 0 {
		t.Fatalf("slots leaked: background %d, all %d", g.background.used(), len(g.slots))
	}
}

// A visitor that gives up while waiting no longer counts toward the shares:
// the first visitor, alone again, can take every free slot.
func TestFairSlotsCancelLeavesTheShare(t *testing.T) {
	g := NewGate(5, time.Minute).model("m") // 4 background slots
	a := BackgroundFor(context.Background(), "a")
	var rel []func()
	for range 4 {
		r, err := g.enter(a, 0)
		if err != nil {
			t.Fatal(err)
		}
		rel = append(rel, r)
	}
	ctx, cancel := context.WithTimeout(BackgroundFor(context.Background(), "b"), 20*time.Millisecond)
	defer cancel()
	if _, err := g.enter(ctx, 0); err == nil {
		t.Fatal("b entered a full gate")
	}
	rel[0]()
	rel[1]()
	for range 2 { // a holds 2 of 4; with b gone its share is all 4
		ctx, cancel := context.WithTimeout(a, time.Second)
		r, err := g.enter(ctx, 0)
		cancel()
		if err != nil {
			t.Fatalf("a lone visitor was held to a stale share: %v", err)
		}
		rel = append(rel, r)
	}
	for _, r := range rel[2:] {
		r()
	}
	if g.background.used() != 0 {
		t.Fatalf("background slots leaked: %d", g.background.used())
	}
}
