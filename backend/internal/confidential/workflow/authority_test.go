package workflow

import (
	"context"
	"errors"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"testing"
	"time"
)

func TestAuthorityVersionsInputsChecksAccessAndRejectsDeletedCases(t *testing.T) {
	ctx := context.Background()
	cs := store.NewMemory()
	_ = cs.Put(ctx, store.Case{ID: "case-one", Owner: "owner", Facts: "Cotton from Vietnam"})
	pol, _ := confidential.NewPolicy("product", 1, "processor-a", time.Minute)
	a, err := NewAuthority(txstore.NewMemKV(), cs, pol, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	p := confidential.Principal{Tenant: "tenant", Subject: "subject"}
	allow := true
	ctx = a.WithAccess(ctx, p, func(context.Context, store.PrivacyHeader, confidential.Purpose) error {
		if !allow {
			return confidential.ErrDenied
		}
		return nil
	})
	if _, err := a.BeginSource(ctx, p, "case-one", "case", "input-a", false, uint64(0)); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("stale acquisition accepted: %v", err)
	}
	sc, err := a.Begin(ctx, p, "case-one", "input-a", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Authorize(ctx, p, sc, confidential.PurposeCustomerWorkflow); err != nil {
		t.Fatal(err)
	}
	other, err := a.BeginSource(ctx, p, "case-one", "chat", "question", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Authorize(ctx, p, sc, confidential.PurposeCustomerWorkflow); err != nil {
		t.Fatalf("independent source invalidated case: %v", err)
	}
	if other.Source == sc.Source {
		t.Fatal("source identities collapsed")
	}
	again, _ := a.Begin(ctx, p, "case-one", "input-a", false)
	if sc != again {
		t.Fatal("same source did not reuse context")
	}
	next, _ := a.Begin(ctx, p, "case-one", "input-b", false)
	if next.SourceVersion != sc.SourceVersion+1 {
		t.Fatal("source version not minted")
	}
	if err = a.Authorize(ctx, p, sc, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("old source: %v", err)
	}
	maintenance := sc
	maintenance.Source = "maintenance"
	if err = a.Authorize(ctx, p, maintenance, confidential.PurposeMaintenance); err != nil {
		t.Fatalf("authorized maintenance denied: %v", err)
	}
	allow = false
	if err = a.Authorize(ctx, p, next, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrDenied) {
		t.Fatal(err)
	}
	allow = true
	_, _ = cs.Update(ctx, "case-one", func(c *store.Case) error { c.Facts = "Wool from Thailand"; return nil })
	if err = a.Authorize(ctx, p, next, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("edited inputs: %v", err)
	}
	next, err = a.Begin(ctx, p, "case-one", "input-b", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Tombstone(ctx, "case-one"); err != nil {
		t.Fatal(err)
	}
	if err = a.Authorize(ctx, p, next, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("deleted: %v", err)
	}
	if _, err = a.Begin(ctx, p, "case-one", "input-c", false); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("resurrection: %v", err)
	}
}
func TestPendingSourceAttachesOnlyToItsAuthorizedCaseAndExpires(t *testing.T) {
	ctx := context.Background()
	kv := txstore.NewMemKV()
	cs := store.NewMemory()
	now := time.Now()
	pol, _ := confidential.NewPolicy("product", 1, "processor", time.Minute)
	a, _ := NewAuthority(kv, cs, pol, func() time.Time { return now })
	if err := a.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	p := confidential.Principal{Tenant: "t", Subject: "s"}
	ctx = a.WithAccess(ctx, p, func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return nil })
	sc, err := a.Begin(ctx, p, "pending", "input", true)
	if err != nil {
		t.Fatal(err)
	}
	_ = cs.Put(ctx, store.Case{ID: "pending", Owner: "owner", Facts: "Cotton"})
	if err = a.Attach(ctx, p, sc); err != nil {
		t.Fatal(err)
	}
	if err = a.Authorize(ctx, p, sc, confidential.PurposeCustomerWorkflow); err != nil {
		t.Fatal(err)
	}
	expired, _ := a.Begin(ctx, p, "expired", "input", true)
	now = now.Add(time.Hour)
	cleaned := false
	a.SetPendingCleanup(func(_ context.Context, tenant, caseID string) error {
		if tenant == "t" && caseID == "expired" {
			cleaned = true
		}
		return nil
	})
	if _, err := a.SweepExpiredPending(ctx, 10); err != nil || !cleaned {
		t.Fatalf("pending cleanup: %v %v", cleaned, err)
	}
	if err = a.Authorize(ctx, p, expired, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("expired pending source %v", err)
	}
}

func TestAuthorityNeedsGrantAndCannotSwitchRecipientAtSameVersion(t *testing.T) {
	ctx := context.Background()
	kv := txstore.NewMemKV()
	cs := store.NewMemory()
	p1, _ := confidential.NewPolicy("product", 1, "processor-a", time.Minute)
	a, _ := NewAuthority(kv, cs, p1, time.Now)
	if err := a.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Begin(ctx, confidential.Principal{Tenant: "t", Subject: "s"}, "pending", "input", true); !errors.Is(err, confidential.ErrDenied) {
		t.Fatal(err)
	}
	p2, _ := confidential.NewPolicy("product", 1, "processor-b", time.Minute)
	b, _ := NewAuthority(kv, cs, p2, time.Now)
	if err := b.Activate(ctx); !errors.Is(err, confidential.ErrUntrustedPolicy) {
		t.Fatal(err)
	}
	p2.Version = 2
	b, _ = NewAuthority(kv, cs, p2, time.Now)
	if err := b.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.Current(ctx); !errors.Is(err, confidential.ErrUntrustedPolicy) {
		t.Fatalf("old runtime still current: %v", err)
	}
}
