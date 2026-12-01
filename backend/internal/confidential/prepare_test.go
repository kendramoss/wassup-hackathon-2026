package confidential_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

func TestPrepareExtendsTheContextWithoutALease(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	first, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	if strings.Contains(out, "Oddleigh") {
		t.Fatalf("setup leaked: %s", out)
	}
	leases := e.store.Leases()
	var again string
	prep, err := e.svc.Prepare(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(pr *confidential.Projector) error {
		pr.SeedKnown()
		var err error
		again, err = pr.Text(confidential.FieldFree, note+" Also call Wendell Quillfeather at +1 415 555 0134.")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if e.store.Leases() != leases {
		t.Fatalf("Prepare must not mint a lease: %d -> %d", leases, e.store.Leases())
	}
	if strings.Contains(again, "Oddleigh") || strings.Contains(again, "415") {
		t.Fatalf("prepare leaked: %s", again)
	}
	if prep.Context.Entries <= first.Context.Entries {
		t.Fatalf("new values must extend the context: %d -> %d", first.Context.Entries, prep.Context.Entries)
	}
	if err := prep.View.CheckTokens(again); err != nil {
		t.Fatalf("prepared text must use minted tokens: %v", err)
	}
	// the earlier tokens are stable in the extended context
	if !strings.Contains(again, firstToken(out)) {
		t.Fatalf("the known person kept its token: %q vs %q", again, out)
	}
}

func firstToken(s string) string { return confidential.TokenPattern.FindString(s) }

func TestPrepareNeedsAModelPurposeAndAuthorization(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	build := func(pr *confidential.Projector) error { return nil }
	if _, err := e.svc.Prepare(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, build); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("a human purpose must not prepare: %v", err)
	}
	if _, err := e.svc.Prepare(context.Background(), alice("t2"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, build); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("a foreign tenant: %v", err)
	}
	if _, err := e.svc.Prepare(context.Background(), confidential.Principal{Tenant: "t1", Subject: "mallory"}, scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, build); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("an ungranted subject: %v", err)
	}
}

func TestSeedKnownMakesEveryKnownValueDetectedByTheInventory(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	var out string
	_, err := e.svc.Prepare(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(pr *confidential.Projector) error {
		pr.SeedKnown()
		var err error
		out, err = pr.Text(confidential.FieldFree, "tarquin oddleigh signs the declaration")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(out), "oddleigh") {
		t.Fatalf("a known value in another spelling must still be replaced: %s", out)
	}
}

func TestOpenLeaseAtChecksTheLeaseAndReturnsAtLeastItsPinnedView(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	c, _ := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	l, v, err := e.svc.OpenLeaseAt(context.Background(), alice("t1"), c.Lease.ID, c.Context.Entries)
	if err != nil || l.ID != c.Lease.ID || v.Len() != c.Context.Entries {
		t.Fatalf("%v %d", err, v.Len())
	}
	if _, _, err := e.svc.OpenLeaseAt(context.Background(), alice("t1"), c.Lease.ID, c.Context.Entries+5); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("more entries than the context holds: %v", err)
	}
	if _, _, err := e.svc.OpenLeaseAt(context.Background(), confidential.Principal{Tenant: "t1", Subject: "mallory"}, c.Lease.ID, 0); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("another subject: %v", err)
	}
	if err := e.svc.ReleaseLease(context.Background(), alice("t1"), c.Lease.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.OpenLeaseAt(context.Background(), alice("t1"), c.Lease.ID, 0); !errors.Is(err, confidential.ErrNotFound) {
		t.Fatalf("a released lease must not open: %v", err)
	}
	// the saved map outlives the lease
	if _, err := e.svc.OpenContext(context.Background(), alice("t1"), c.Context, confidential.PurposeCustomerWorkflow); err != nil {
		t.Fatalf("releasing a lease must not destroy the context: %v", err)
	}
}

func TestLeaseContextMintsABoundedLeaseOnAnExistingContext(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	c, _ := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	l, err := e.svc.LeaseContext(context.Background(), alice("t1"), c.Context, confidential.PurposeCustomerWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	if l.ID == c.Lease.ID || l.Subject != "alice" || l.Purpose != confidential.PurposeCustomerWorkflow || l.Scope != c.Context.Scope || l.Entries != c.Context.Entries {
		t.Fatalf("%+v", l)
	}
	if !l.Expires.After(l.Issued) || l.Expires.Sub(l.Issued) > time.Hour {
		t.Fatalf("a lease needs a bounded lifetime: %v", l.Expires.Sub(l.Issued))
	}
	e.clock.Advance(2 * time.Hour)
	if _, _, err := e.svc.OpenLeaseAt(context.Background(), alice("t1"), l.ID, 0); !errors.Is(err, confidential.ErrLeaseExpired) {
		t.Fatalf("%v", err)
	}
	if _, err := e.svc.LeaseContext(context.Background(), alice("t1"), c.Context, confidential.PurposeHuman); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("a human purpose gets no model lease: %v", err)
	}
	if _, err := e.svc.LeaseContext(context.Background(), alice("t2"), c.Context, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("a foreign tenant: %v", err)
	}
	if err := e.svc.DeleteCase(context.Background(), alice("t1"), "t1", "c1"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.LeaseContext(context.Background(), alice("t1"), c.Context, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("a deleted case gets no lease: %v", err)
	}
}
