package confidentialtest

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

var epoch = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func sc(tenant, caseID string, v uint64) confidential.Scope {
	return confidential.Scope{Tenant: tenant, Case: caseID, Source: "s", SourceVersion: v, Policy: confidential.PolicyRef{ID: "p", Version: 1}}
}

func rec(s confidential.Scope, rev uint64) confidential.Record {
	return confidential.Record{Scope: s, Revision: rev, KeyID: "k", Sealed: "sv1:opaque"}
}

// RunStoreSuite checks that a confidential.Store honours the atomic
// semantics its documentation requires. Run it against every adapter.
func RunStoreSuite(t *testing.T, newStore func() confidential.Store) {
	ctx := context.Background()

	t.Run("compare and set", func(t *testing.T) {
		st := newStore()
		if _, err := st.GetContext(ctx, sc("t", "c", 1)); !errors.Is(err, confidential.ErrNotFound) {
			t.Fatalf("absent: %v", err)
		}
		if err := st.PutContext(ctx, rec(sc("t", "c", 1), 1), 0); err != nil {
			t.Fatal(err)
		}
		if err := st.PutContext(ctx, rec(sc("t", "c", 1), 1), 0); !errors.Is(err, confidential.ErrConflict) {
			t.Fatalf("second create must conflict: %v", err)
		}
		if err := st.PutContext(ctx, rec(sc("t", "c", 1), 3), 1); !errors.Is(err, confidential.ErrConflict) {
			t.Fatalf("a skipped revision must conflict: %v", err)
		}
		if err := st.PutContext(ctx, rec(sc("t", "c", 1), 2), 1); err != nil {
			t.Fatal(err)
		}
		if err := st.PutContext(ctx, rec(sc("t", "c", 1), 2), 1); !errors.Is(err, confidential.ErrConflict) {
			t.Fatalf("a stale writer must conflict: %v", err)
		}
	})

	t.Run("one winner among concurrent creators", func(t *testing.T) {
		st := newStore()
		var wins, conflicts atomic.Int32
		var wg sync.WaitGroup
		for i := 0; i < 32; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				switch err := st.PutContext(ctx, rec(sc("t", "c", 1), 1), 0); {
				case err == nil:
					wins.Add(1)
				case errors.Is(err, confidential.ErrConflict):
					conflicts.Add(1)
				default:
					t.Errorf("unexpected store error: %v", err)
				}
			}()
		}
		wg.Wait()
		if wins.Load() != 1 || conflicts.Load() != 31 {
			t.Fatalf("wins=%d conflicts=%d", wins.Load(), conflicts.Load())
		}
	})

	t.Run("tenant isolation", func(t *testing.T) {
		st := newStore()
		_ = st.PutContext(ctx, rec(sc("t1", "c", 1), 1), 0)
		_ = st.PutContext(ctx, rec(sc("t2", "c", 1), 1), 0)
		got, err := st.ListCase(ctx, "t1", "c")
		if err != nil || len(got) != 1 || got[0].Scope.Tenant != "t1" {
			t.Fatalf("list leaked or lost records: %v %v", got, err)
		}
		if _, err := st.GetContext(ctx, sc("t3", "c", 1)); !errors.Is(err, confidential.ErrNotFound) {
			t.Fatalf("another tenant read: %v", err)
		}
	})

	t.Run("lease needs its context", func(t *testing.T) {
		st := newStore()
		l := confidential.Lease{ID: "ls_a", Scope: sc("t", "c", 1), Expires: epoch.Add(time.Hour)}
		if err := st.AcquireLease(ctx, l); !errors.Is(err, confidential.ErrNotFound) {
			t.Fatalf("lease without a context: %v", err)
		}
		_ = st.PutContext(ctx, rec(sc("t", "c", 1), 1), 0)
		if err := st.AcquireLease(ctx, l); err != nil {
			t.Fatal(err)
		}
		if got, err := st.GetLease(ctx, "ls_a"); err != nil || got.ID != "ls_a" {
			t.Fatalf("get lease: %v", err)
		}
		if err := st.DeleteLease(ctx, "ls_a"); err != nil {
			t.Fatal(err)
		}
		if err := st.DeleteLease(ctx, "ls_a"); err != nil {
			t.Fatalf("delete must be idempotent: %v", err)
		}
		if _, err := st.GetContext(ctx, sc("t", "c", 1)); err != nil {
			t.Fatalf("releasing a lease must not remove the context: %v", err)
		}
	})

	t.Run("expiry sweeps leases only", func(t *testing.T) {
		st := newStore()
		_ = st.PutContext(ctx, rec(sc("t", "c", 1), 1), 0)
		now := epoch
		_ = st.AcquireLease(ctx, confidential.Lease{ID: "old", Scope: sc("t", "c", 1), Expires: now.Add(-time.Second)})
		_ = st.AcquireLease(ctx, confidential.Lease{ID: "new", Scope: sc("t", "c", 1), Expires: now.Add(time.Hour)})
		n, err := st.DeleteExpiredLeases(ctx, now)
		if err != nil || n != 1 {
			t.Fatalf("swept %d %v", n, err)
		}
		if _, err := st.GetLease(ctx, "new"); err != nil {
			t.Fatal(err)
		}
		if _, err := st.GetContext(ctx, sc("t", "c", 1)); err != nil {
			t.Fatalf("sweep removed a context: %v", err)
		}
	})

	t.Run("delete tombstones the case", func(t *testing.T) {
		st := newStore()
		_ = st.PutContext(ctx, rec(sc("t", "c", 1), 1), 0)
		_ = st.PutContext(ctx, rec(sc("t", "other", 1), 1), 0)
		_ = st.AcquireLease(ctx, confidential.Lease{ID: "ls", Scope: sc("t", "c", 1), Expires: epoch.Add(time.Hour)})
		if err := st.DeleteCase(ctx, "t", "c"); err != nil {
			t.Fatal(err)
		}
		if err := st.DeleteCase(ctx, "t", "c"); err != nil {
			t.Fatalf("delete twice: %v", err)
		}
		if _, err := st.GetLease(ctx, "ls"); !errors.Is(err, confidential.ErrNotFound) {
			t.Fatalf("lease survived delete: %v", err)
		}
		if _, err := st.GetContext(ctx, sc("t", "c", 1)); !errors.Is(err, confidential.ErrDeleted) {
			t.Fatalf("read after delete: %v", err)
		}
		if _, err := st.ListCase(ctx, "t", "c"); !errors.Is(err, confidential.ErrDeleted) {
			t.Fatalf("list after delete: %v", err)
		}
		if err := st.PutContext(ctx, rec(sc("t", "c", 2), 1), 0); !errors.Is(err, confidential.ErrDeleted) {
			t.Fatalf("a late write must not resurrect the case: %v", err)
		}
		if err := st.AcquireLease(ctx, confidential.Lease{ID: "late", Scope: sc("t", "c", 1), Expires: epoch.Add(time.Hour)}); !errors.Is(err, confidential.ErrDeleted) {
			t.Fatalf("a late lease: %v", err)
		}
		if _, err := st.GetContext(ctx, sc("t", "other", 1)); err != nil {
			t.Fatalf("another case was affected: %v", err)
		}
	})

	t.Run("delete racing lease acquisition", func(t *testing.T) {
		for i := 0; i < 50; i++ {
			st := newStore()
			_ = st.PutContext(ctx, rec(sc("t", "c", 1), 1), 0)
			var wg sync.WaitGroup
			wg.Add(2)
			go func() { defer wg.Done(); _ = st.DeleteCase(ctx, "t", "c") }()
			go func() {
				defer wg.Done()
				_ = st.AcquireLease(ctx, confidential.Lease{ID: "ls", Scope: sc("t", "c", 1), Expires: epoch.Add(time.Hour)})
			}()
			wg.Wait()
			if _, err := st.GetLease(ctx, "ls"); err == nil {
				t.Fatal("a lease outlived the deletion of its case")
			}
		}
	})
}
