package workflow

import (
	"context"
	"errors"
	"fmt"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"os"
	"testing"
	"time"
)

func TestWorkflowAuthorityOnFirestoreTransactions(t *testing.T) {
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Skip("Firestore emulator required for shared policy/source authority evidence")
	}
	ctx := context.Background()
	cs, err := store.NewFirestore(ctx, fmt.Sprintf("demo-authority-%d", time.Now().UnixNano()), "")
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	if err = cs.Put(ctx, store.Case{ID: "case-authority", Owner: "owner", Facts: "Cotton from Vietnam"}); err != nil {
		t.Fatal(err)
	}
	pol, _ := confidential.NewPolicy("product", 1, "processor-test", time.Minute)
	a, err := NewAuthority(cs.PrivacyKV(), cs, pol, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	p := confidential.Principal{Tenant: "tenant", Subject: "subject"}
	allow := true
	ctx = a.WithAccess(ctx, p, func(_ context.Context, h store.PrivacyHeader, _ confidential.Purpose) error {
		if h.Owner != "owner" || !allow {
			return confidential.ErrDenied
		}
		return nil
	})
	source, err := a.BeginSource(ctx, p, "case-authority", "ask", "digest-one", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Authorize(ctx, p, source, confidential.PurposeCustomerWorkflow); err != nil {
		t.Fatal(err)
	}
	newer, err := a.BeginSource(ctx, p, "case-authority", "ask", "digest-two", false)
	if err != nil {
		t.Fatal(err)
	}
	if newer.SourceVersion != source.SourceVersion+1 {
		t.Fatal("source version not advanced")
	}
	if err = a.Authorize(ctx, p, source, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatal(err)
	}
	allow = false
	if err = a.Authorize(ctx, p, newer, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrDenied) {
		t.Fatal(err)
	}
	allow = true
	if err = a.Tombstone(ctx, "case-authority"); err != nil {
		t.Fatal(err)
	}
	if err = a.Authorize(ctx, p, newer, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatal(err)
	}
}
