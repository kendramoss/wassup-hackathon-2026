package workflow

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"testing"
	"time"
)

type importClaimRaceKV struct {
	txstore.KV
	before func()
}

func (k *importClaimRaceKV) RunTx(ctx context.Context, f func(txstore.Tx) error) error {
	if hook := k.before; hook != nil {
		k.before = nil
		hook()
	}
	return k.KV.RunTx(ctx, f)
}
func TestImportClaimRechecksSourceVersionInsideAtomicClaim(t *testing.T) {
	base := txstore.NewMemKV()
	kv := &importClaimRaceKV{KV: base}
	pol, _ := confidential.NewPolicy("p", 1, "processor", time.Minute)
	a, _ := NewAuthority(kv, store.NewMemory(), pol, time.Now)
	_ = a.Activate(context.Background())
	p := confidential.Principal{Tenant: "tenant", Subject: "subject"}
	ctx := a.WithAccess(context.Background(), p, func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return nil })
	source, _ := a.BeginSource(ctx, p, "source", "upload", "v1", true)
	ref, e := a.SaveUpload(ctx, p, source, confidential.Artifact{KeyID: "k", Sealed: "cipher"}, "")
	if e != nil {
		t.Fatal(e)
	}
	target, _ := a.BeginSource(ctx, p, "target", "predict", "target", true)
	kv.before = func() {
		if e := base.RunTx(ctx, func(tx txstore.Tx) error {
			head, _, e := tx.Get(heads, id(source.Case, source.Source))
			if e != nil {
				return e
			}
			head["version"] = int64(source.SourceVersion + 1)
			return tx.Set(heads, id(source.Case, source.Source), head)
		}); e != nil {
			t.Fatal(e)
		}
	}
	if e = a.ClaimImport(ctx, p, ref, target); e == nil {
		t.Fatal("source invalidated between preliminary authorization and claim was accepted")
	}
	root, _, _ := base.Get(ctx, roots, id(target.Case))
	if root["import_source"] != nil {
		t.Fatal("failed claim partially committed")
	}
}
