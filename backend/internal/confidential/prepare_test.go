package confidential_test

import (
	"context"
	"errors"
	"strings"
	"testing"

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
