package workflow

import (
	"context"
	"encoding/json"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"strings"
	"testing"
	"time"
)

func TestImportedTargetOwnsItsVocabularyAfterSourceExpiry(t *testing.T) {
	now := time.Now()
	kv := txstore.NewMemKV()
	cases := store.NewMemory()
	pol, _ := confidential.NewPolicy("p", 1, "processor", time.Minute)
	a, _ := NewAuthority(kv, cases, pol, func() time.Time { return now })
	_ = a.Activate(context.Background())
	st, _ := txstore.New(kv)
	rt, e := enforce.New(enforce.Config{Keys: confidential.Keyring{Current: "test", Keys: map[string][]byte{"test": []byte(strings.Repeat("x", 32))}}, Store: st, Pinger: st, Authorizer: a, Detector: confidential.NewDetector(confidential.NewNER()), Now: func() time.Time { return now }, Policy: pol})
	if e != nil {
		t.Fatal(e)
	}
	p := confidential.Principal{Tenant: "tenant", Subject: "subject"}
	ctx := a.WithAccess(context.Background(), p, func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return nil })
	src, _ := a.BeginSource(ctx, p, "upload-case", "upload", "source", true)
	compiled, value, e := CompileValue(ctx, rt, p, src, nil, map[string]any{"facts": "Contact: Tarquin Oddleigh. Cotton from Vietnam woven in Thailand."})
	if e != nil {
		t.Fatal(e)
	}
	_ = rt.Service().ReleaseLease(ctx, p, compiled.Lease.ID)
	raw, _ := json.Marshal(value)
	sealed, e := rt.Service().SealArtifact(ctx, p, src, confidential.PurposeCustomerWorkflow, "source", string(raw))
	if e != nil {
		t.Fatal(e)
	}
	ref, e := a.SaveUpload(ctx, p, src, sealed, "")
	if e != nil {
		t.Fatal(e)
	}
	target, _ := a.BeginSource(ctx, p, "new-target", "predict", "target", true)
	if e = a.ClaimImport(ctx, p, ref, target); e != nil {
		t.Fatal(e)
	}
	if e = a.ClaimImport(ctx, p, ref, target); e == nil {
		t.Fatal("target claim replay accepted")
	}
	targetCompiled, out, e := CompileImportedValue(ctx, rt, p, src, target, nil, value)
	if e != nil {
		t.Fatal(e)
	}
	facts := out.(map[string]any)["facts"].(string)
	sourceFacts := value.(map[string]any)["facts"].(string)
	if facts == sourceFacts || strings.Contains(facts, "Oddleigh") || !strings.Contains(facts, "Thailand") {
		t.Fatal("target did not independently re-tokenize legal source")
	}
	_ = rt.Service().ReleaseLease(ctx, p, targetCompiled.Lease.ID)
	if e = cases.Put(ctx, store.Case{ID: target.Case, Owner: "owner", Facts: facts}); e != nil {
		t.Fatal(e)
	}
	if e = a.Attach(ctx, p, target); e != nil {
		t.Fatal(e)
	}
	if e = a.ValidateImportPublication(ctx, p, target); e != nil {
		t.Fatal(e)
	}
	a.SetPendingCleanup(func(ctx context.Context, tenant, id string) error { return st.DeleteCase(ctx, tenant, id) })
	now = now.Add(31 * time.Minute)
	if _, e = a.SweepExpiredPending(ctx, 100); e != nil {
		t.Fatal(e)
	}
	if _, _, e = a.ResolveUpload(ctx, p, ref.ID); e == nil {
		t.Fatal("expired source imported")
	}
	restored, e := rt.Service().RestoreValue(ctx, p, target.Case, confidential.PurposeHuman, map[string]any{"facts": facts})
	if e != nil || !strings.Contains(restored.(map[string]any)["facts"].(string), "Oddleigh") {
		t.Fatalf("source expiry destroyed target %v", e)
	}
}

func TestImportClaimRejectsExpiredDeletedRevokedAndChangedSources(t *testing.T) {
	for _, change := range []string{"expiry", "delete", "revoke", "version"} {
		t.Run(change, func(t *testing.T) {
			now := time.Now()
			kv := txstore.NewMemKV()
			cases := store.NewMemory()
			pol, _ := confidential.NewPolicy("p", 1, "processor", time.Minute)
			a, _ := NewAuthority(kv, cases, pol, func() time.Time { return now })
			_ = a.Activate(context.Background())
			p := confidential.Principal{Tenant: "t", Subject: "u"}
			allowSource := true
			ctx := a.WithAccess(context.Background(), p, func(_ context.Context, h store.PrivacyHeader, _ confidential.Purpose) error {
				if h.ID == "source" && !allowSource {
					return confidential.ErrDenied
				}
				return nil
			})
			src, _ := a.BeginSource(ctx, p, "source", "upload", "v1", true)
			ref, e := a.SaveUpload(ctx, p, src, confidential.Artifact{KeyID: "k", Sealed: "cipher"}, "")
			if e != nil {
				t.Fatal(e)
			}
			target, _ := a.BeginSource(ctx, p, "target", "predict", "target", true)
			switch change {
			case "expiry":
				now = now.Add(31 * time.Minute)
			case "delete":
				_ = a.Tombstone(ctx, src.Case)
			case "revoke":
				allowSource = false
			case "version":
				_, _ = a.BeginSource(ctx, p, src.Case, src.Source, "v2", true)
			}
			if e = a.ClaimImport(ctx, p, ref, target); e == nil {
				t.Fatal("invalid source claimed")
			}
		})
	}
}
