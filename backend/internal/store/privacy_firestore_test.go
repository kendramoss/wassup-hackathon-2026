package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/confidentialtest"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
)

// TestPrivacyStoreOnTheFirestoreEmulator runs the Store conformance suite over
// REAL Firestore transactions. It is skipped, and says so, without an emulator:
//
//	gcloud emulators firestore start --host-port=localhost:8681
//	FIRESTORE_EMULATOR_HOST=localhost:8681 go test ./internal/store -run PrivacyStore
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
