package workflow

import (
	"context"
	"errors"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"strings"
	"testing"
	"time"
)

func TestSupplierSourcesInvalidateBoundSendsAndLateWrites(t *testing.T) {
	ctx := context.Background()
	kv := txstore.NewMemKV()
	cs := store.NewMemory()
	if err := cs.Put(ctx, store.Case{ID: "supplier-case", Owner: "owner", Facts: "Cotton from Vietnam"}); err != nil {
		t.Fatal(err)
	}
	pol, _ := confidential.NewPolicy("product", 1, "processor", time.Minute)
	auth, _ := NewAuthority(kv, cs, pol, time.Now)
	if err := auth.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	st, _ := txstore.New(kv)
	rt, err := enforce.New(enforce.Config{Keys: confidential.Keyring{Current: "key", Keys: map[string][]byte{"key": []byte(strings.Repeat("x", 32))}}, Store: st, Pinger: st, Authorizer: auth, Detector: confidential.NewDetector(confidential.NewNER()), Now: time.Now, Policy: pol})
	if err != nil {
		t.Fatal(err)
	}
	p := confidential.Principal{Tenant: "tenant", Subject: "subject"}
	ctx = auth.WithAccess(ctx, p, func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return nil })
	raw := llm.FakeText("ok")
	model := rt.GuardModel(raw, "test")
	now := time.Now().UTC()
	changes := []struct {
		name   string
		change func(*store.Case)
	}{
		{"request creation", func(c *store.Case) {
			c.SupplierRequests = []store.SupplierRequest{{ID: "request", SupplierName: "Example supplier", ExpiresAt: now.Add(time.Hour), Parts: []store.SupplierPart{{Index: 0, Name: "Cotton"}}}}
		}},
		{"declaration", func(c *store.Case) {
			c.SupplierRequests[0].Answers = []store.SupplierAnswer{{Part: 0, PartName: "Cotton", Origin: "Thailand", HowMade: "Woven in Thailand", ValidUntil: "2030-01-01", AnsweredAt: now}}
		}},
		{"origin correction", func(c *store.Case) { c.SupplierRequests[0].Answers[0].Origin = "Vietnam" }},
		{"manufacturing explanation", func(c *store.Case) { c.SupplierRequests[0].Answers[0].HowMade = "Dyed then woven in Vietnam" }},
		{"revocation", func(c *store.Case) { c.SupplierRequests[0].RevokedAt = &now }},
	}
	for i, change := range changes {
		t.Run(change.name, func(t *testing.T) {
			header, _ := cs.PrivacyHeader(ctx, "supplier-case")
			sc, e := auth.Begin(ctx, p, "supplier-case", change.name, false)
			if e != nil {
				t.Fatal(e)
			}
			compiled, _, e := CompileValue(ctx, rt, p, sc, nil, map[string]any{"facts": "Cotton from Vietnam"})
			if e != nil {
				t.Fatal(e)
			}
			bound, op, e := rt.BindCompiled(ctx, p, confidential.PurposeCustomerWorkflow, compiled)
			if e != nil {
				t.Fatal(e)
			}
			defer op.End()
			if _, e = cs.Update(ctx, "supplier-case", func(c *store.Case) error { change.change(c); return nil }); e != nil {
				t.Fatal(e)
			}
			req := llm.Request{Model: "fake", Messages: []llm.Message{{Role: llm.RoleUser, Content: "Cotton from Vietnam"}}}
			if _, e = model.Generate(bound, req); !errors.Is(e, enforce.ErrBlocked) {
				t.Fatalf("supplier mutation %d did not stop send: %v", i, e)
			}
			stale := store.WithPrivacyWrite(bound, "supplier-case", header.SourceVersion, func(ctx context.Context) error {
				return auth.Authorize(ctx, p, sc, confidential.PurposeCustomerWorkflow)
			})
			if _, e = cs.Update(stale, "supplier-case", func(c *store.Case) error { c.Prediction.DecisiveStep = "obsolete"; return nil }); e == nil {
				t.Fatal("obsolete supplier result committed")
			}
		})
	}
	before, _ := cs.PrivacyHeader(ctx, "supplier-case")
	_, err = cs.Update(ctx, "supplier-case", func(c *store.Case) error {
		viewed := now.Add(time.Minute)
		c.SupplierRequests[0].FirstViewedAt = &viewed
		c.SupplierRequests[0].CreatedAt = viewed
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := cs.PrivacyHeader(ctx, "supplier-case")
	if after.SourceVersion != before.SourceVersion {
		t.Fatal("passive supplier metadata invalidated input revision")
	}
}
