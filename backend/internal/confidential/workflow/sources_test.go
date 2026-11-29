package workflow

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"testing"
	"time"
)

func TestUploadedSourceMetadataExpiresAndCannotCrossTenantOrResurrect(t *testing.T) {
	now := time.Now()
	kv := txstore.NewMemKV()
	cs := store.NewMemory()
	pol, _ := confidential.NewPolicy("p", 1, "processor", time.Minute)
	a, _ := NewAuthority(kv, cs, pol, func() time.Time { return now })
	ctx := context.Background()
	if e := a.Activate(ctx); e != nil {
		t.Fatal(e)
	}
	p := confidential.Principal{Tenant: "tenant", Subject: "uploader"}
	ctx = a.WithAccess(ctx, p, func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return nil })
	sc, e := a.BeginSource(ctx, p, "pending-case", "upload", "digest", true)
	if e != nil {
		t.Fatal(e)
	}
	ref, e := a.SaveUpload(ctx, p, sc, confidential.Artifact{KeyID: "key", Sealed: "cipher"}, "")
	if e != nil {
		t.Fatal(e)
	}
	got, artifact, e := a.ResolveUpload(ctx, p, ref.ID)
	if e != nil || got.Scope != sc || artifact.Sealed != "cipher" {
		t.Fatalf("resolve %v %v", got, e)
	}
	other := confidential.Principal{Tenant: "foreign", Subject: "uploader"}
	foreign := a.WithAccess(context.Background(), other, func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return nil })
	if _, _, e = a.ResolveUpload(foreign, other, ref.ID); e == nil {
		t.Fatal("foreign source access")
	}
	now = now.Add(31 * time.Minute)
	if _, _, e = a.ResolveUpload(ctx, p, ref.ID); e == nil {
		t.Fatal("expired upload")
	}
	now = now.Add(-31 * time.Minute)
	if e = a.Tombstone(ctx, sc.Case); e != nil {
		t.Fatal(e)
	}
	if _, _, e = a.ResolveUpload(ctx, p, ref.ID); e == nil {
		t.Fatal("deleted source resurrected")
	}
	if e = a.FinishDeletion(ctx, sc.Case); e != nil {
		t.Fatal(e)
	}
	if rows, e := kv.Find(ctx, uploads, "case", sc.Case, 10); e != nil || len(rows) != 0 {
		t.Fatal("deleted upload ciphertext retained", e)
	}
}
func TestAttachedSourcePayloadExpiresWithoutDeletingSavedCase(t *testing.T) {
	now := time.Now()
	kv := txstore.NewMemKV()
	cs := store.NewMemory()
	pol, _ := confidential.NewPolicy("p", 1, "processor", time.Minute)
	a, _ := NewAuthority(kv, cs, pol, func() time.Time { return now })
	_ = a.Activate(context.Background())
	p := confidential.Principal{Tenant: "tenant", Subject: "subject"}
	ctx := a.WithAccess(context.Background(), p, func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return nil })
	sc, _ := a.BeginSource(ctx, p, "attached", "upload", "input", true)
	_, e := a.SaveUpload(ctx, p, sc, confidential.Artifact{KeyID: "k", Sealed: "cipher"}, "")
	if e != nil {
		t.Fatal(e)
	}
	_ = cs.Put(ctx, store.Case{ID: sc.Case, Facts: "Cotton from Vietnam"})
	if e = a.Attach(ctx, p, sc); e != nil {
		t.Fatal(e)
	}
	a.SetPendingCleanup(func(context.Context, string, string) error { t.Fatal("saved case cleanup invoked"); return nil })
	now = now.Add(31 * time.Minute)
	if _, e = a.SweepExpiredPending(ctx, 100); e != nil {
		t.Fatal(e)
	}
	rows, e := kv.Find(ctx, uploads, "case", sc.Case, 100)
	if e != nil || len(rows) != 0 {
		t.Fatal("expired source payload retained")
	}
	if _, e = cs.Get(ctx, sc.Case); e != nil {
		t.Fatal("saved case removed")
	}
}
func TestWorkspaceUploadRechecksSharedPendingAccess(t *testing.T) {
	kv := txstore.NewMemKV()
	pol, _ := confidential.NewPolicy("p", 1, "processor", time.Minute)
	a, _ := NewAuthority(kv, store.NewMemory(), pol, time.Now)
	_ = a.Activate(context.Background())
	p := confidential.Principal{Tenant: "team", Subject: "human"}
	check := func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return nil }
	ctx := a.WithAccess(context.Background(), p, check)
	sc, e := a.BeginSource(ctx, p, "pending-workspace", "upload", "input", true)
	if e != nil {
		t.Fatal(e)
	}
	ref, e := a.SaveUpload(ctx, p, sc, confidential.Artifact{KeyID: "k", Sealed: "cipher"}, "ws_opaque")
	if e != nil {
		t.Fatal(e)
	}
	key := confidential.Principal{Tenant: "team", Subject: "connection-key"}
	called := false
	kc := a.WithAccess(context.Background(), key, func(_ context.Context, h store.PrivacyHeader, _ confidential.Purpose) error {
		called = h.Workspace == "ws_opaque"
		if !called {
			return confidential.ErrDenied
		}
		return nil
	})
	if _, _, e = a.ResolveUpload(kc, key, ref.ID); e != nil || !called {
		t.Fatalf("workspace reference %v checked=%v", e, called)
	}
	denied := a.WithAccess(context.Background(), key, func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return confidential.ErrDenied })
	if _, _, e = a.ResolveUpload(denied, key, ref.ID); e == nil {
		t.Fatal("revoked connection read source")
	}
}
