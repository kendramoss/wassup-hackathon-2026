package workflow

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"sync/atomic"
	"testing"
	"time"
)

type pausedMissingHeader struct {
	inner            store.PrivacyHeaders
	entered, release chan struct{}
	paused           atomic.Bool
}

func (h *pausedMissingHeader) PrivacyHeader(ctx context.Context, id string) (store.PrivacyHeader, error) {
	meta, err := h.inner.PrivacyHeader(ctx, id)
	if h.paused.CompareAndSwap(false, true) {
		close(h.entered)
		select {
		case <-h.release:
		case <-ctx.Done():
			return store.PrivacyHeader{}, ctx.Err()
		}
	}
	return meta, err
}
func TestPendingSweepDoesNotDeleteANewerAttachedSource(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	kv := txstore.NewMemKV()
	cs := store.NewMemory()
	now := time.Now()
	pol, _ := confidential.NewPolicy("product", 1, "processor", time.Minute)
	a, _ := NewAuthority(kv, cs, pol, func() time.Time { return now })
	if err := a.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	p := confidential.Principal{Tenant: "tenant", Subject: "subject"}
	ctx = a.WithAccess(ctx, p, func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return nil })
	if _, err := a.Begin(ctx, p, "pending", "old", true); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	paused := &pausedMissingHeader{inner: cs, entered: make(chan struct{}), release: make(chan struct{})}
	a.headers = paused
	dropped := false
	a.SetPendingCleanup(func(context.Context, string, string) error { dropped = true; return nil })
	done := make(chan error, 1)
	go func() { _, err := a.SweepExpiredPending(ctx, 100); done <- err }()
	select {
	case <-paused.entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	newer, err := a.Begin(ctx, p, "pending", "new", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = cs.Put(ctx, store.Case{ID: "pending", Owner: "owner", Facts: "Cotton"}); err != nil {
		t.Fatal(err)
	}
	if err = a.Attach(ctx, p, newer); err != nil {
		t.Fatal(err)
	}
	close(paused.release)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if dropped {
		t.Fatal("stale pending sweep deleted a renewed, attached source")
	}
	if err = a.Authorize(ctx, p, newer, confidential.PurposeCustomerWorkflow); err != nil {
		t.Fatalf("new attached source was tombstoned: %v", err)
	}
}
