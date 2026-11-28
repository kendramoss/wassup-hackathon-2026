package txstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/confidentialtest"
)

func (m *MemKV) abort(n int)       { m.mu.Lock(); m.abortNext = n; m.mu.Unlock() }
func (m *MemKV) failOnce(e error)  { m.mu.Lock(); m.failNext = e; m.mu.Unlock() }
func (m *MemKV) attemptCount() int { m.mu.Lock(); defer m.mu.Unlock(); return m.attempts }
func (m *MemKV) count(col string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.cols[col])
}
func (m *MemKV) corrupt(col, field string, v any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.cols[col] {
		d.doc[field] = v
	}
}
func (m *MemKV) dump() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fmt.Sprintf("%v", m.cols)
}

func newStore(t *testing.T) (*Store, *MemKV) {
	t.Helper()
	kv := NewMemKV()
	s, err := New(kv)
	if err != nil {
		t.Fatal(err)
	}
	return s, kv
}

// The same conformance suite every Store adapter must pass.
func TestStorePassesTheConformanceSuite(t *testing.T) {
	confidentialtest.RunStoreSuite(t, func() confidential.Store { s, _ := newStore(t); return s })
}

func TestNewRefusesAMissingKV(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("a store needs a transactional backend")
	}
}

var (
	ctx   = context.Background()
	scope = confidential.Scope{Tenant: "t", Case: "c", Source: "s", SourceVersion: 1, Policy: confidential.PolicyRef{ID: "p", Version: 1}}
	rec1  = confidential.Record{Scope: scope, Revision: 1, KeyID: "k", Sealed: "sv1:opaque"}
)

func TestContextWriteRetriesAfterAConflictingCommit(t *testing.T) {
	s, kv := newStore(t)
	kv.abort(3)
	if err := s.PutContext(ctx, rec1, 0); err != nil {
		t.Fatalf("a transaction invalidated three times must run again: %v", err)
	}
	if kv.attemptCount() < 4 {
		t.Fatalf("the transaction body must have been retried, attempts=%d", kv.attemptCount())
	}
	if got, err := s.GetContext(ctx, scope); err != nil || got.Revision != 1 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestPersistentContentionIsAnErrorNotASilentSuccess(t *testing.T) {
	s, kv := newStore(t)
	kv.abort(1000)
	err := s.PutContext(ctx, rec1, 0)
	if !errors.Is(err, ErrContended) {
		t.Fatalf("want ErrContended, got %v", err)
	}
	kv.abort(0)
	if _, err := s.GetContext(ctx, scope); !errors.Is(err, confidential.ErrNotFound) {
		t.Fatalf("nothing may have been written: %v", err)
	}
}

func TestRevisionIsDecidedInsideTheTransaction(t *testing.T) {
	// many writers race to move revision 1 -> 2; exactly one may win.
	s, _ := newStore(t)
	if err := s.PutContext(ctx, rec1, 0); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins, conflicts := 0, 0
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := rec1
			r.Revision, r.Sealed = 2, fmt.Sprintf("sv1:w%d", i)
			err := s.PutContext(ctx, r, 1)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, confidential.ErrConflict):
				conflicts++
			default:
				t.Errorf("unexpected: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if wins != 1 || conflicts != 23 {
		t.Fatalf("wins=%d conflicts=%d", wins, conflicts)
	}
}

func TestDeletionIsLogicallyCompleteBeforePhysicalCleanup(t *testing.T) {
	s, kv := newStore(t)
	for v := uint64(1); v <= 3; v++ {
		sc := scope
		sc.SourceVersion = v
		if err := s.PutContext(ctx, confidential.Record{Scope: sc, Revision: 1, KeyID: "k", Sealed: "sv1:x"}, 0); err != nil {
			t.Fatal(err)
		}
		if err := s.AcquireLease(ctx, confidential.Lease{ID: fmt.Sprintf("ls_%d", v), Scope: sc, Expires: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	// the tombstone commits, then the physical cleanup fails midway
	kv.failDeletes = true
	if err := s.DeleteCase(ctx, "t", "c"); err == nil {
		t.Fatal("an interrupted cleanup must be reported so retention retries")
	}
	if kv.count(ColContexts) == 0 {
		t.Fatal("test setup: cleanup was supposed to be interrupted")
	}
	// ...yet the case is already dead for every reader and writer
	if _, err := s.GetContext(ctx, scope); !errors.Is(err, confidential.ErrDeleted) {
		t.Fatalf("read: %v", err)
	}
	if _, err := s.ListCase(ctx, "t", "c"); !errors.Is(err, confidential.ErrDeleted) {
		t.Fatalf("list: %v", err)
	}
	if _, err := s.GetLease(ctx, "ls_1"); !errors.Is(err, confidential.ErrNotFound) {
		t.Fatalf("a lease of a deleted case must not open: %v", err)
	}
	if err := s.PutContext(ctx, confidential.Record{Scope: scope, Revision: 2, KeyID: "k", Sealed: "sv1:y"}, 1); !errors.Is(err, confidential.ErrDeleted) {
		t.Fatalf("write: %v", err)
	}
	if err := s.AcquireLease(ctx, confidential.Lease{ID: "late", Scope: scope, Expires: time.Now().Add(time.Hour)}); !errors.Is(err, confidential.ErrDeleted) {
		t.Fatalf("late lease: %v", err)
	}
	// a second call finishes the physical cleanup
	kv.failDeletes = false
	if err := s.DeleteCase(ctx, "t", "c"); err != nil {
		t.Fatal(err)
	}
	if kv.count(ColContexts) != 0 || kv.count(ColLeases) != 0 {
		t.Fatalf("physical cleanup incomplete: %d contexts %d leases", kv.count(ColContexts), kv.count(ColLeases))
	}
	if kv.count(ColTombstones) != 1 {
		t.Fatal("the tombstone must stay so nothing can be resurrected")
	}
}

func TestDeletionRacingEveryWriterNeverLeavesAnythingBehind(t *testing.T) {
	for i := 0; i < 40; i++ {
		s, kv := newStore(t)
		_ = s.PutContext(ctx, rec1, 0)
		var wg sync.WaitGroup
		wg.Add(3)
		go func() { defer wg.Done(); _ = s.DeleteCase(ctx, "t", "c") }()
		go func() {
			defer wg.Done()
			_ = s.AcquireLease(ctx, confidential.Lease{ID: "ls", Scope: scope, Expires: time.Now().Add(time.Hour)})
		}()
		go func() {
			defer wg.Done()
			r := rec1
			r.Revision = 2
			_ = s.PutContext(ctx, r, 1)
		}()
		wg.Wait()
		if err := s.DeleteCase(ctx, "t", "c"); err != nil { // retention's retry
			t.Fatal(err)
		}
		if kv.count(ColContexts) != 0 || kv.count(ColLeases) != 0 {
			t.Fatalf("iteration %d: a document survived the deletion", i)
		}
	}
}

func TestStoreHoldsOnlySealedAndValueFreeData(t *testing.T) {
	s, kv := newStore(t)
	_ = s.PutContext(ctx, confidential.Record{Scope: scope, Revision: 1, KeyID: "k", Sealed: "sv1:Zm9v"}, 0)
	_ = s.AcquireLease(ctx, confidential.Lease{ID: "ls_x", Scope: scope, Subject: "alice", Purpose: confidential.PurposeCustomerWorkflow, Expires: time.Now().Add(time.Hour)})
	d := kv.dump()
	for _, banned := range []string{"Tarquin", "@", "+1"} {
		if strings.Contains(d, banned) {
			t.Fatalf("unexpected content %q in store", banned)
		}
	}
}

func TestOutagesAreNotMistakenForNotFound(t *testing.T) {
	s, kv := newStore(t)
	boom := errors.New("backend down")
	kv.failOnce(boom)
	if _, err := s.GetContext(ctx, scope); !errors.Is(err, boom) {
		t.Fatalf("an outage must surface as itself, got %v", err)
	}
	kv.failOnce(boom)
	if err := s.PutContext(ctx, rec1, 0); !errors.Is(err, boom) {
		t.Fatalf("%v", err)
	}
	kv.failOnce(boom)
	if _, err := s.ListCase(ctx, "t", "c"); !errors.Is(err, boom) {
		t.Fatalf("%v", err)
	}
	if outcome := confidential.Outcome(fmt.Errorf("%w: %v", confidential.ErrStoreUnavailable, boom)); outcome != "privacy_service_unavailable" {
		t.Fatal(outcome)
	}
}

func TestMalformedDocumentsFailClosed(t *testing.T) {
	s, kv := newStore(t)
	_ = s.PutContext(ctx, rec1, 0)
	kv.corrupt(ColContexts, "revision", "not a number")
	if _, err := s.GetContext(ctx, scope); err == nil || errors.Is(err, confidential.ErrNotFound) {
		t.Fatalf("a corrupt record must be an error, not a miss: %v", err)
	}
}

func TestPingWritesAndRemovesAProbeWithoutATombstone(t *testing.T) {
	s, kv := newStore(t)
	if err := s.Ping(ctx, "probe-1"); err != nil {
		t.Fatal(err)
	}
	if kv.count(ColProbe) != 0 || kv.count(ColTombstones) != 0 {
		t.Fatal("ping must leave nothing behind")
	}
	kv.failOnce(errors.New("permission denied"))
	if err := s.Ping(ctx, "probe-2"); err == nil {
		t.Fatal("a failing store must fail the probe")
	}
}

func TestReadsAfterWritesAreRejectedLikeFirestore(t *testing.T) {
	kv := NewMemKV()
	err := kv.RunTx(ctx, func(tx Tx) error {
		_ = tx.Set("c", "a", Doc{"x": int64(1)})
		_, _, err := tx.Get("c", "a")
		return err
	})
	if err == nil {
		t.Fatal("MemKV must enforce the reads-before-writes rule")
	}
}
