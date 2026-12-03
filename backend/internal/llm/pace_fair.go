package llm

import (
	"context"
	"sync"
)

type backgroundOwnerKey struct{}

// BackgroundFor is Background for one visitor's work: owner names the visitor
// (an owner hash or client key). While visitors' background calls compete
// for a model's background slots, each gets an equal share, so one visitor's
// plan search does not queue another's behind all of its moves (#1345). A
// visitor alone may still use every background slot.
func BackgroundFor(ctx context.Context, owner string) context.Context {
	return context.WithValue(Background(ctx), backgroundOwnerKey{}, owner)
}

func backgroundOwner(ctx context.Context) string {
	o, _ := ctx.Value(backgroundOwnerKey{}).(string)
	return o
}

// fairSlots is a model's background slots, shared fairly between owners: an
// owner takes a slot only while it holds fewer than ceil(cap / active owners),
// where an owner is active while it holds or waits for a slot. Calls already
// running are never cut short; the share applies to the next slot taken.
type fairSlots struct {
	cap int

	mu      sync.Mutex
	inUse   int
	held    map[string]int
	waiting map[string]int
	changed chan struct{} // closed and replaced on every change
}

func newFairSlots(n int) *fairSlots {
	return &fairSlots{cap: n, held: map[string]int{}, waiting: map[string]int{}, changed: make(chan struct{})}
}

func (f *fairSlots) acquire(ctx context.Context, owner string) error {
	f.mu.Lock()
	f.waiting[owner]++
	for {
		if f.inUse < f.cap && f.held[owner] < f.shareLocked() {
			f.dropWaitLocked(owner)
			f.held[owner]++
			f.inUse++
			f.signalLocked()
			f.mu.Unlock()
			return nil
		}
		ch := f.changed
		f.mu.Unlock()
		select {
		case <-ch:
			f.mu.Lock()
		case <-ctx.Done():
			f.mu.Lock()
			f.dropWaitLocked(owner)
			f.signalLocked() // the active-owner count may have dropped
			f.mu.Unlock()
			return ctx.Err()
		}
	}
}

func (f *fairSlots) release(owner string) {
	f.mu.Lock()
	f.inUse--
	if f.held[owner]--; f.held[owner] <= 0 {
		delete(f.held, owner)
	}
	f.signalLocked()
	f.mu.Unlock()
}

// shareLocked is ceil(cap / active owners); the caller is waiting, so at
// least one owner is active.
func (f *fairSlots) shareLocked() int {
	active := len(f.held)
	for o := range f.waiting {
		if f.held[o] == 0 {
			active++
		}
	}
	return (f.cap + active - 1) / max(active, 1)
}

func (f *fairSlots) dropWaitLocked(owner string) {
	if f.waiting[owner]--; f.waiting[owner] <= 0 {
		delete(f.waiting, owner)
	}
}

func (f *fairSlots) signalLocked() {
	close(f.changed)
	f.changed = make(chan struct{})
}

// used is the number of background slots taken (tests).
func (f *fairSlots) used() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inUse
}
