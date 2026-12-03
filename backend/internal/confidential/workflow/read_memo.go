package workflow

import (
	"context"
	"sync"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

type readMemoKey struct{}

type memoDoc struct {
	doc txstore.Doc
	ok  bool
}

type readMemo struct {
	mu     sync.Mutex
	docs   map[string]memoDoc
	checks map[store.PrivacyHeader]map[confidential.Purpose]bool
}

// WithReadMemo lets one read-only request reuse the active policy and the
// access checks it passed. A check is kept per full case header, so a case
// changed or deleted mid-request is checked again.
func WithReadMemo(ctx context.Context) context.Context {
	return context.WithValue(ctx, readMemoKey{}, &readMemo{docs: map[string]memoDoc{}, checks: map[store.PrivacyHeader]map[confidential.Purpose]bool{}})
}

func memoOf(ctx context.Context) *readMemo {
	m, _ := ctx.Value(readMemoKey{}).(*readMemo)
	return m
}

func (a *Authority) get(ctx context.Context, col, key string) (txstore.Doc, bool, error) {
	m := memoOf(ctx)
	if m == nil {
		return a.kv.Get(ctx, col, key)
	}
	k := col + "\x00" + key
	m.mu.Lock()
	v, hit := m.docs[k]
	m.mu.Unlock()
	if hit {
		return v.doc, v.ok, nil
	}
	d, ok, err := a.kv.Get(ctx, col, key)
	if err == nil {
		m.mu.Lock()
		m.docs[k] = memoDoc{d, ok}
		m.mu.Unlock()
	}
	return d, ok, err
}

func (g access) checkMemo(ctx context.Context, h store.PrivacyHeader, purpose confidential.Purpose) error {
	m := memoOf(ctx)
	if m == nil {
		return g.check(ctx, h, purpose)
	}
	m.mu.Lock()
	passed := m.checks[h][purpose]
	m.mu.Unlock()
	if passed {
		return nil
	}
	if err := g.check(ctx, h, purpose); err != nil {
		return err
	}
	m.mu.Lock()
	if m.checks[h] == nil {
		m.checks[h] = map[confidential.Purpose]bool{}
	}
	m.checks[h][purpose] = true
	m.mu.Unlock()
	return nil
}
