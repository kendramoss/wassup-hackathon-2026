package adcvd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/blob"
)

// After a restart a new check over the same store answers a part read before
// with no model call (#1077).
func TestScopeFirstStoredReadingsSurviveARestart(t *testing.T) {
	store := blob.Dir{Dir: t.TempDir()}
	first := newScripted(`{"possible":[1]}`, readIn, nil, nil)
	sf, _ := NewScopeFirst(first, "gemini-4-argon")
	sf.SetStore(store)
	tb := refineTable()
	if r := tb.CheckScopeFirst(Input{Parts: []Part{wheelPart()}}, sf).Parts[0]; r.Status != StatusPossible {
		t.Fatalf("first run = %s", r.Status)
	}
	if n := len(first.Calls()); n != 2 {
		t.Fatalf("%d calls on the first run, want 2", n)
	}

	again := newScripted(`{"possible":[]}`, readOut, nil, nil)
	sf2, _ := NewScopeFirst(again, "gemini-4-argon")
	sf2.SetStore(store)
	r := tb.CheckScopeFirst(Input{Parts: []Part{wheelPart()}}, sf2).Parts[0]
	if r.Status != StatusPossible || len(r.Matches) != 1 || !strings.Contains(r.Matches[0].ScopeClause, "steel wheels") {
		t.Fatalf("after a restart = %+v, want the stored answer", r)
	}
	if n := len(again.Calls()); n != 0 {
		t.Errorf("%d model calls after a restart, want 0", n)
	}
}

// Stored readings are served even when the request allows no model call: the
// case view's pending answer uses them.
func TestScopeFirstStoredReadingsNeedNoCallBudget(t *testing.T) {
	store := blob.Dir{Dir: t.TempDir()}
	sf, _ := NewScopeFirst(newScripted(`{"possible":[1]}`, readIn, nil, nil), "gemini-4-argon")
	sf.SetStore(store)
	tb := refineTable()
	tb.CheckScopeFirst(Input{Parts: []Part{wheelPart()}}, sf)

	m := newScripted(`{"possible":[1]}`, readIn, nil, nil)
	sf2, _ := NewScopeFirst(m, "gemini-4-argon")
	sf2.SetStore(store)
	r := tb.CheckScopeFirstCtx(context.Background(), Input{Parts: []Part{wheelPart()}}, sf2, 0).Parts[0]
	if r.Status != StatusPossible || len(m.Calls()) != 0 {
		t.Errorf("no-call check over a stored answer = %s with %d calls, want possible exposure and none", r.Status, len(m.Calls()))
	}
	other := Part{Name: "Steel wheel for a boat trailer, 13 inch", Origin: "China"}
	if r := tb.CheckScopeFirstCtx(context.Background(), Input{Parts: []Part{other}}, sf2, 0).Parts[0]; r.Status != StatusNotChecked || len(m.Calls()) != 0 {
		t.Errorf("no-call check of a new part = %s with %d calls, want not checked and none", r.Status, len(m.Calls()))
	}
}

// Another model reads afresh: the stored key carries the model and the prompt
// versions.
func TestScopeFirstStoredReadingsAreVersioned(t *testing.T) {
	store := blob.Dir{Dir: t.TempDir()}
	sf, _ := NewScopeFirst(newScripted(`{"possible":[1]}`, readIn, nil, nil), "gemini-4-argon")
	sf.SetStore(store)
	tb := refineTable()
	tb.CheckScopeFirst(Input{Parts: []Part{wheelPart()}}, sf)

	m := newScripted(`{"possible":[1]}`, readOut, nil, nil)
	sf2, _ := NewScopeFirst(m, "gemini-3.8-flash")
	sf2.SetStore(store)
	if r := tb.CheckScopeFirst(Input{Parts: []Part{wheelPart()}}, sf2).Parts[0]; r.Status != StatusNone {
		t.Errorf("another model = %s, want its own answer", r.Status)
	}
	if n := len(m.Calls()); n != 2 {
		t.Errorf("another model made %d calls, want 2", n)
	}
	if k1, k2 := sf.readKey("x"), sf2.readKey("x"); k1 == k2 {
		t.Error("read keys do not depend on the model")
	}
	if !strings.Contains(sf.readKey("x"), "adcvd-read-") || !strings.HasPrefix(sf.screenStoreKey("x"), "adcvd-screen-") {
		t.Error("stored keys are not prefixed")
	}
}

// Stored keys are hashes: no part text is in a key.
func TestScopeFirstStoredKeysHoldNoPartText(t *testing.T) {
	dir := t.TempDir()
	sf, _ := NewScopeFirst(newScripted(`{"possible":[1]}`, readIn, nil, nil), "gemini-4-argon")
	sf.SetStore(blob.Dir{Dir: dir})
	refineTable().CheckScopeFirst(Input{Parts: []Part{wheelPart()}}, sf)
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) != 2 {
		t.Fatalf("%d stored entries (%v), want a screen and a reading", len(ents), err)
	}
	for _, e := range ents {
		n := strings.ToLower(e.Name())
		if strings.Contains(n, "wheel") || strings.Contains(n, "trailer") || strings.Contains(n, "china") {
			t.Errorf("key %q holds part text", e.Name())
		}
	}
}

type brokenStore struct {
	mu         sync.Mutex
	gets, puts int
}

func (b *brokenStore) Get(context.Context, string) ([]byte, bool, error) {
	b.mu.Lock()
	b.gets++
	b.mu.Unlock()
	return nil, false, errors.New("store down")
}

func (b *brokenStore) Put(context.Context, string, []byte) error {
	b.mu.Lock()
	b.puts++
	b.mu.Unlock()
	return errors.New("store down")
}

// A failing store changes nothing: the model is asked and the answer kept in
// memory, as without a store.
func TestScopeFirstStoreErrorsFallBack(t *testing.T) {
	bs := &brokenStore{}
	m := newScripted(`{"possible":[1]}`, readIn, nil, nil)
	sf, _ := NewScopeFirst(m, "gemini-4-argon")
	sf.SetStore(bs)
	tb := refineTable()
	for i := 0; i < 2; i++ {
		if r := tb.CheckScopeFirst(Input{Parts: []Part{wheelPart()}}, sf).Parts[0]; r.Status != StatusPossible {
			t.Fatalf("run %d with a broken store = %s", i, r.Status)
		}
	}
	if n := len(m.Calls()); n != 2 {
		t.Errorf("%d calls, want 2 (memory still holds the answers)", n)
	}
	if bs.gets == 0 || bs.puts == 0 {
		t.Errorf("store was not tried: %d gets, %d puts", bs.gets, bs.puts)
	}
}

// A stored entry that does not decode, or does not fit the question, is a miss.
func TestScopeFirstBadStoredEntriesAreMisses(t *testing.T) {
	dir := t.TempDir()
	store := blob.Dir{Dir: dir}
	sf, _ := NewScopeFirst(newScripted(`{"possible":[1]}`, readIn, nil, nil), "gemini-4-argon")
	sf.SetStore(store)
	tb := refineTable()
	tb.CheckScopeFirst(Input{Parts: []Part{wheelPart()}}, sf)
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if err := os.WriteFile(filepath.Join(dir, e.Name()), []byte(`{"verdict":"maybe"`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := newScripted(`{"possible":[1]}`, readIn, nil, nil)
	sf2, _ := NewScopeFirst(m, "gemini-4-argon")
	sf2.SetStore(store)
	if r := tb.CheckScopeFirst(Input{Parts: []Part{wheelPart()}}, sf2).Parts[0]; r.Status != StatusPossible || len(m.Calls()) != 2 {
		t.Errorf("over bad entries = %s with %d calls, want a fresh answer with 2", r.Status, len(m.Calls()))
	}
}
