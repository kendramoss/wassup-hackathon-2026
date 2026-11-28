package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/confidentialtest"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
)

// TestPrivacyStoreOnTheFirestoreEmulator runs the Store conformance suite over
// REAL Firestore transactions. It is skipped, and says so, without an emulator.
// Run it against the local Firestore emulator (needs a JRE and firebase-tools
// installed in an isolated directory; no project, credentials or network
// resources besides the emulator jar download):
//
//	firebase emulators:exec --config <dir>/firebase.json --project demo-privacy-test \
//	    --only firestore "go test -count=1 -v -run PrivacyStore ./internal/store"
//
// where firebase.json holds {"emulators":{"firestore":{"host":"127.0.0.1","port":8681}}}.
// This is the Task 7 validation gate for the adapter.
//
// Without it the transaction semantics are proven only against txstore.MemKV,
// which implements the same optimistic contract; the Firestore adapter itself
// is unproven until this test has run.
func TestPrivacyStoreOnTheFirestoreEmulator(t *testing.T) {
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST not set: the Firestore adapter is NOT exercised by this run")
	}
	ctx := context.Background()
	confidentialtest.RunStoreSuite(t, func() confidential.Store {
		f, err := NewFirestore(ctx, fmt.Sprintf("privacy-test-%d", time.Now().UnixNano()), "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		s, err := txstore.New(f.PrivacyKV())
		if err != nil {
			t.Fatal(err)
		}
		return s
	})
}

func emulatorStore(t *testing.T) (*txstore.Store, *PrivacyKV) {
	t.Helper()
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST not set: the Firestore adapter is NOT exercised by this run")
	}
	f, err := NewFirestore(context.Background(), fmt.Sprintf("privacy-test-%d", time.Now().UnixNano()), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	kv := f.PrivacyKV()
	s, err := txstore.New(kv)
	if err != nil {
		t.Fatal(err)
	}
	return s, kv
}

func scopeV(v uint64, source string) confidential.Scope {
	return confidential.Scope{Tenant: "t", Case: "c", Source: source, SourceVersion: v, Policy: confidential.PolicyRef{ID: "p", Version: 1}}
}

// Adapter behaviour the shared suite does not reach: the write probe, range
// sweeps and cleanup that span several Firestore batches, and deletion racing
// every kind of writer on real transactions.
func TestPrivacyStoreFirestoreBatchesPingAndDeletionRaces(t *testing.T) {
	ctx := context.Background()
	t.Run("ping leaves nothing behind", func(t *testing.T) {
		s, kv := emulatorStore(t)
		if err := s.Ping(ctx, "probe-1"); err != nil {
			t.Fatal(err)
		}
		if items, err := kv.Find(ctx, txstore.ColProbe, "probe", true, 10); err != nil || len(items) != 0 {
			t.Fatalf("%v %v", items, err)
		}
	})
	t.Run("expiry sweep spans batches", func(t *testing.T) {
		s, kv := emulatorStore(t)
		base := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
		if err := s.PutContext(ctx, confidential.Record{Scope: scopeV(1, "s"), Revision: 1, KeyID: "k", Sealed: "sv1:x"}, 0); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 450; i++ {
			if err := s.AcquireLease(ctx, confidential.Lease{ID: fmt.Sprintf("old%d", i), Scope: scopeV(1, "s"), Expires: base.Add(-time.Minute)}); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.AcquireLease(ctx, confidential.Lease{ID: "live", Scope: scopeV(1, "s"), Expires: base.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		n, err := s.DeleteExpiredLeases(ctx, base)
		if err != nil || n != 450 {
			t.Fatalf("swept %d: %v", n, err)
		}
		if _, err := s.GetLease(ctx, "live"); err != nil {
			t.Fatal(err)
		}
		if items, _ := kv.Find(ctx, txstore.ColLeases, "tenant", "t", 1000); len(items) != 1 {
			t.Fatalf("%d leases left", len(items))
		}
	})
	t.Run("case deletion cleans more than one batch and keeps the tombstone", func(t *testing.T) {
		s, kv := emulatorStore(t)
		for i := 1; i <= 450; i++ {
			sc := scopeV(uint64(i), "s")
			if err := s.PutContext(ctx, confidential.Record{Scope: sc, Revision: 1, KeyID: "k", Sealed: "sv1:x"}, 0); err != nil {
				t.Fatal(err)
			}
			if err := s.AcquireLease(ctx, confidential.Lease{ID: fmt.Sprintf("l%d", i), Scope: sc, Expires: time.Now().Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.DeleteCase(ctx, "t", "c"); err != nil {
			t.Fatal(err)
		}
		for _, col := range []string{txstore.ColContexts, txstore.ColLeases} {
			if items, err := kv.Find(ctx, col, "tenant", "t", 1000); err != nil || len(items) != 0 {
				t.Fatalf("%s: %d left (%v)", col, len(items), err)
			}
		}
		if items, _ := kv.Find(ctx, txstore.ColTombstones, "tenant", "t", 10); len(items) != 1 {
			t.Fatal("the tombstone must remain")
		}
		if err := s.PutContext(ctx, confidential.Record{Scope: scopeV(1, "s"), Revision: 1, KeyID: "k", Sealed: "sv1:y"}, 0); !errors.Is(err, confidential.ErrDeleted) {
			t.Fatalf("no resurrection: %v", err)
		}
	})
	t.Run("deletion racing context writers and lease acquirers", func(t *testing.T) {
		for round := 0; round < 15; round++ {
			s, kv := emulatorStore(t)
			if err := s.PutContext(ctx, confidential.Record{Scope: scopeV(1, "s"), Revision: 1, KeyID: "k", Sealed: "sv1:x"}, 0); err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			wg.Add(3)
			go func() { defer wg.Done(); _ = s.DeleteCase(ctx, "t", "c") }()
			go func() {
				defer wg.Done()
				_ = s.AcquireLease(ctx, confidential.Lease{ID: "ls", Scope: scopeV(1, "s"), Expires: time.Now().Add(time.Hour)})
			}()
			go func() {
				defer wg.Done()
				_ = s.PutContext(ctx, confidential.Record{Scope: scopeV(1, "s"), Revision: 2, KeyID: "k", Sealed: "sv1:z"}, 1)
			}()
			wg.Wait()
			if err := s.DeleteCase(ctx, "t", "c"); err != nil { // retention's retry
				t.Fatal(err)
			}
			for _, col := range []string{txstore.ColContexts, txstore.ColLeases} {
				if items, _ := kv.Find(ctx, col, "tenant", "t", 100); len(items) != 0 {
					t.Fatalf("round %d: a document survived in %s", round, col)
				}
			}
			if _, err := s.GetLease(ctx, "ls"); err == nil {
				t.Fatal("a lease outlived its case")
			}
		}
	})
}
