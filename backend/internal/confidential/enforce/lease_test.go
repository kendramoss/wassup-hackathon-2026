package enforce_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
)

func (f *fixture) compiled(t *testing.T, tenant, caseID string) confidential.Compiled {
	t.Helper()
	f.grant(tenant, caseID)
	c, err := f.rt.Service().Compile(context.Background(), alice(tenant), f.scope(tenant, caseID, 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.Inventory().Add(confidential.ClassPerson, secretName)
		var err error
		f.lastText, err = p.Text(confidential.FieldFree, "Contact "+secretName+" about the cotton fabric from Vietnam.")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *fixture) sends(ctx context.Context) error {
	_, err := f.model.Generate(ctx, simple("hello"))
	return err
}

func TestBindCompiledChecksTheStoredLeaseNotTheCallersCompiledValue(t *testing.T) {
	f := newFixture(t)
	c := f.compiled(t, "t1", "c1")
	bob := confidential.Principal{Tenant: "t1", Subject: "bob"}
	f.auth.Grant("t1", "bob", "c1", confidential.PurposeCustomerWorkflow, confidential.PurposeMCPModel)

	forged := c
	forged.Lease.ID = "ls_forgedforgedforgedforged00"
	if _, _, err := f.rt.BindCompiled(context.Background(), alice("t1"), confidential.PurposeCustomerWorkflow, forged); err == nil {
		t.Fatal("a lease that was never granted must not bind")
	}
	if _, _, err := f.rt.BindCompiled(context.Background(), bob, confidential.PurposeCustomerWorkflow, c); err == nil {
		t.Fatal("a lease granted to alice must not bind for bob")
	}
	if _, _, err := f.rt.BindCompiled(context.Background(), alice("t1"), confidential.PurposeMCPModel, c); err == nil {
		t.Fatal("a customer-workflow lease must not bind as an MCP-model operation")
	}
	moved := c
	moved.Context.Scope.Case = "c2"
	if _, _, err := f.rt.BindCompiled(context.Background(), alice("t1"), confidential.PurposeCustomerWorkflow, moved); err == nil {
		t.Fatal("a Compiled whose scope differs from the stored lease must not bind")
	}
	inflated := c
	inflated.Lease.Expires = c.Lease.Expires.Add(24 * time.Hour)
	ctx, _, err := f.rt.BindCompiled(context.Background(), alice("t1"), confidential.PurposeCustomerWorkflow, inflated)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(31 * time.Minute) // past the stored TTL (30m), not the forged one
	if err := f.sends(ctx); err == nil {
		t.Fatal("the lifetime comes from the stored lease, not from the caller's Compiled")
	}
}

func TestEarlyLeaseReleaseStopsTheNextSendOfABoundOperation(t *testing.T) {
	f := newFixture(t)
	c := f.compiled(t, "t1", "c1")
	ctx, _, err := f.rt.BindCompiled(context.Background(), alice("t1"), confidential.PurposeCustomerWorkflow, c)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.sends(ctx); err != nil {
		t.Fatal(err)
	}
	n := len(f.raw.Calls())
	if err := f.rt.Service().ReleaseLease(context.Background(), alice("t1"), c.Lease.ID); err != nil {
		t.Fatal(err)
	}
	if outcomeOf(t, f.sends(ctx)) != "stale_or_deleted_context" || len(f.raw.Calls()) != n {
		t.Fatal("a released lease must stop the next send")
	}
	// the saved map is untouched
	if _, err := f.rt.Service().OpenContext(context.Background(), alice("t1"), c.Context, confidential.PurposeCustomerWorkflow); err != nil {
		t.Fatalf("releasing a lease must not destroy the context: %v", err)
	}
}

func TestRevokingAccessStopsAnAlreadyBoundOperation(t *testing.T) {
	f := newFixture(t)
	c := f.compiled(t, "t1", "c1")
	ctx, _, err := f.rt.BindCompiled(context.Background(), alice("t1"), confidential.PurposeCustomerWorkflow, c)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.sends(ctx); err != nil {
		t.Fatal(err)
	}
	f.auth.Revoke("t1", "alice", "c1")
	n := len(f.raw.Calls())
	if outcomeOf(t, f.sends(ctx)) != "unknown_caller_classification" || len(f.raw.Calls()) != n {
		t.Fatal("a revoked grant must stop a bound operation at its next send")
	}
}

func TestBindContextIsBoundedByARealLeaseAndEndReleasesIt(t *testing.T) {
	f := newFixture(t)
	c := f.compiled(t, "t1", "c1")
	leases := f.kv.Len(txstore.ColLeases)
	ctx, op, err := f.rt.BindContext(context.Background(), alice("t1"), c.Context, confidential.PurposeCustomerWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	if f.kv.Len(txstore.ColLeases) != leases+1 {
		t.Fatal("BindContext must take a real lease")
	}
	if err := f.sends(ctx); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(31 * time.Minute)
	if outcomeOf(t, f.sends(ctx)) != "stale_or_deleted_context" {
		t.Fatal("a BindContext operation must expire with its lease")
	}

	ctx2, op2, err := f.rt.BindContext(context.Background(), alice("t1"), c.Context, confidential.PurposeCustomerWorkflow)
	if err == nil {
		_ = ctx2
	}
	_ = op
	// End releases the lease but keeps the vocabulary
	before := f.kv.Len(txstore.ColLeases)
	op2.End()
	if f.kv.Len(txstore.ColLeases) != before-1 {
		t.Fatalf("End must release the operation's lease: %d -> %d", before, f.kv.Len(txstore.ColLeases))
	}
	if _, err := f.rt.Service().OpenContext(context.Background(), alice("t1"), c.Context, confidential.PurposeCustomerWorkflow); err != nil {
		t.Fatalf("End must not destroy the saved map: %v", err)
	}
	if got, err := f.rt.Service().RestoreText(context.Background(), alice("t1"), c.Context.Scope, confidential.PurposeHuman, f.lastText); err != nil || !strings.Contains(got, secretName) {
		t.Fatalf("a person must still be able to restore the saved case after the operation ended: %q %v", got, err)
	}
	if outcomeOf(t, f.sends(ctx2)) != "stale_or_deleted_context" {
		t.Fatal("an ended operation cannot send")
	}
}

var _ = enforce.ErrBlocked
