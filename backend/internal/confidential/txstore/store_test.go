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

// hookKV wraps a KV for tests: it injects REAL conflicting commits (a second
// transaction rewrites a document the first one read, so the optimistic
// commit is invalidated and the body runs again), outages and delete
// failures, and records everything written. Production KVs carry no hooks.
type hookKV struct {
	KV
	mu          sync.Mutex
	conflicts   int
	attempts    int
	failNext    error
	failDeletes bool
	written     []string
}

type recTx struct {
	Tx
	h     *hookKV
	reads [][2]string // existing documents read, (col, id)
	scans []string
}

func (t *recTx) Get(col, id string) (Doc, bool, error) {
	d, ok, err := t.Tx.Get(col, id)
	if ok {
		t.reads = append(t.reads, [2]string{col, id})
	}
	return d, ok, err
}

func (t *recTx) Find(col, field string, value any) ([]Item, error) {
	t.scans = append(t.scans, col)
	return t.Tx.Find(col, field, value)
}

func (t *recTx) Set(col, id string, d Doc) error {
	t.h.mu.Lock()
	t.h.written = append(t.h.written, fmt.Sprintf("%v", d))
	t.h.mu.Unlock()
	return t.Tx.Set(col, id, d)
}

func (h *hookKV) take() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	e := h.failNext
	h.failNext = nil
	return e
}

func (h *hookKV) RunTx(ctx context.Context, fn func(Tx) error) error {
	if err := h.take(); err != nil {
		return err
	}
	return h.KV.RunTx(ctx, func(tx Tx) error {
		h.mu.Lock()
		h.attempts++
		h.mu.Unlock()
		rt := &recTx{Tx: tx, h: h}
		if err := fn(rt); err != nil {
			return err
		}
		h.mu.Lock()
		conflict := h.conflicts > 0
		if conflict {
			h.conflicts--
		}
		h.mu.Unlock()
		if conflict {
			// a concurrent commit to what this attempt read
			for _, r := range rt.reads {
				_ = h.KV.RunTx(ctx, func(tx2 Tx) error {
					d, ok, err := tx2.Get(r[0], r[1])
					if err != nil || !ok {
						return err
					}
					return tx2.Set(r[0], r[1], d)
				})
			}
			for _, col := range rt.scans {
				_ = h.KV.RunTx(ctx, func(tx2 Tx) error { return tx2.Set(col, "noise", Doc{"noise": true}) })
				_ = h.KV.DeleteMany(ctx, col, []string{"noise"})
			}
		}
		return nil
	})
}

func (h *hookKV) Get(ctx context.Context, col, id string) (Doc, bool, error) {
	if err := h.take(); err != nil {
		return nil, false, err
	}
	return h.KV.Get(ctx, col, id)
}

func (h *hookKV) Find(ctx context.Context, col, field string, value any, limit int) ([]Item, error) {
	if err := h.take(); err != nil {
		return nil, err
	}
	return h.KV.Find(ctx, col, field, value, limit)
}

func (h *hookKV) DeleteMany(ctx context.Context, col string, ids []string) error {
	h.mu.Lock()
	fd := h.failDeletes
	h.mu.Unlock()
	if fd {
		return errors.New("injected delete failure")
	}
	if err := h.take(); err != nil {
		return err
	}
	return h.KV.DeleteMany(ctx, col, ids)
}

func (h *hookKV) conflict(n int)        { h.mu.Lock(); h.conflicts = n; h.mu.Unlock() }
func (h *hookKV) failOnce(e error)      { h.mu.Lock(); h.failNext = e; h.mu.Unlock() }
func (h *hookKV) setFailDeletes(b bool) { h.mu.Lock(); h.failDeletes = b; h.mu.Unlock() }
func (h *hookKV) attemptCount() int     { h.mu.Lock(); defer h.mu.Unlock(); return h.attempts }
func (h *hookKV) dump() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.written, "\n")
}

// testKV is the MemKV under test plus its hooked front.
type testKV struct {
	*hookKV
	mem *MemKV
}

func (k testKV) count(col string) int { return k.mem.Len(col) }

// corrupt rewrites one field of every document of col directly in the backing
// store.
func (k testKV) corrupt(col, field string, v any) {
	k.mem.mu.Lock()
	defer k.mem.mu.Unlock()
	for _, d := range k.mem.cols[col] {
		d.doc[field] = v
	}
}

func newStore(t *testing.T) (*Store, testKV) {
	t.Helper()
	mem := NewMemKV()
	kv := testKV{hookKV: &hookKV{KV: mem}, mem: mem}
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
	_ = s.PutContext(ctx, rec1, 0)
	kv.conflict(3)
	before := kv.attemptCount()
	rec2 := rec1
	rec2.Revision = 2
	if err := s.PutContext(ctx, rec2, 1); err != nil {
		t.Fatalf("a transaction invalidated three times must run again: %v", err)
	}
	if got := kv.attemptCount() - before; got < 4 {
		t.Fatalf("the transaction body must have been retried after real conflicts, attempts=%d", got)
	}
	if got, err := s.GetContext(ctx, scope); err != nil || got.Revision != 2 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestPersistentContentionIsAnErrorNotASilentSuccess(t *testing.T) {
	s, kv := newStore(t)
	_ = s.PutContext(ctx, rec1, 0)
	kv.conflict(1000)
	rec2 := rec1
	rec2.Revision = 2
	err := s.PutContext(ctx, rec2, 1)
	if !errors.Is(err, ErrContended) {
		t.Fatalf("want ErrContended, got %v", err)
	}
	kv.conflict(0)
	if got, err := s.GetContext(ctx, scope); err != nil || got.Revision != 1 {
		t.Fatalf("nothing may have been written: %v %v", got.Revision, err)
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
	kv.setFailDeletes(true)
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
	kv.setFailDeletes(false)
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
	if d == "" {
		t.Fatal("the hook recorded no writes")
	}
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
