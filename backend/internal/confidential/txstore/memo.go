package txstore

import (
	"context"
	"maps"
	"strings"
	"sync"
)

// A read memo lets one read-only view read each document once (#1157). A
// list row re-checked the same case, policy, root and head documents about
// 90 times, one round trip after another. Only plain reads are remembered;
// transactions always read fresh, and a write forgets the remembered
// documents of the collections it wrote.
type readMemo struct {
	mu    sync.Mutex
	docs  map[string]memoDoc
	other map[string]any
}

type memoDoc struct {
	doc Doc
	ok  bool
}

type memoKey struct{}

// WithReadMemo starts a read memo for a read-only view.
func WithReadMemo(ctx context.Context) context.Context {
	return context.WithValue(ctx, memoKey{}, &readMemo{docs: map[string]memoDoc{}, other: map[string]any{}})
}

func memoOf(ctx context.Context) *readMemo {
	m, _ := ctx.Value(memoKey{}).(*readMemo)
	return m
}

// Remember returns fn's value for key, calling fn once per read memo. Without
// a memo it always calls fn. Errors are not remembered.
func Remember[T any](ctx context.Context, key string, fn func() (T, error)) (T, error) {
	m := memoOf(ctx)
	if m == nil {
		return fn()
	}
	m.mu.Lock()
	if v, ok := m.other[key]; ok {
		m.mu.Unlock()
		return v.(T), nil
	}
	m.mu.Unlock()
	v, err := fn()
	if err == nil {
		m.mu.Lock()
		m.other[key] = v
		m.mu.Unlock()
	}
	return v, err
}

type memoKV struct{ KV }

// Memoized returns kv with plain reads served from the context's read memo.
func Memoized(kv KV) KV {
	if _, ok := kv.(memoKV); ok || kv == nil {
		return kv
	}
	return memoKV{kv}
}

func (k memoKV) Get(ctx context.Context, col, id string) (Doc, bool, error) {
	m := memoOf(ctx)
	if m == nil {
		return k.KV.Get(ctx, col, id)
	}
	key := col + "\x00" + id
	m.mu.Lock()
	if d, ok := m.docs[key]; ok {
		m.mu.Unlock()
		return maps.Clone(d.doc), d.ok, nil
	}
	m.mu.Unlock()
	d, ok, err := k.KV.Get(ctx, col, id)
	if err == nil {
		m.mu.Lock()
		m.docs[key] = memoDoc{maps.Clone(d), ok}
		m.mu.Unlock()
	}
	return d, ok, err
}

func (k memoKV) RunTx(ctx context.Context, fn func(Tx) error) error {
	m := memoOf(ctx)
	if m == nil {
		return k.KV.RunTx(ctx, fn)
	}
	var mu sync.Mutex
	written := map[string]bool{}
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		m.forget(written)
	}()
	return k.KV.RunTx(ctx, func(tx Tx) error { return fn(writeTracker{tx, &mu, written}) })
}

func (k memoKV) DeleteMany(ctx context.Context, col string, ids []string) error {
	if m := memoOf(ctx); m != nil {
		defer m.forget(map[string]bool{col: true})
	}
	return k.KV.DeleteMany(ctx, col, ids)
}

// writeTracker records the collections a transaction writes, so only their
// remembered documents are forgotten.
type writeTracker struct {
	Tx
	mu      *sync.Mutex
	written map[string]bool
}

func (w writeTracker) Set(col, id string, d Doc) error {
	w.mu.Lock()
	w.written[col] = true
	w.mu.Unlock()
	return w.Tx.Set(col, id, d)
}

func (w writeTracker) Delete(col, id string) error {
	w.mu.Lock()
	w.written[col] = true
	w.mu.Unlock()
	return w.Tx.Delete(col, id)
}

func (m *readMemo) forget(cols map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for col := range cols {
		for key := range m.docs {
			if strings.HasPrefix(key, col+"\x00") {
				delete(m.docs, key)
			}
		}
		for key := range m.other {
			if strings.HasPrefix(key, col+"\x00") {
				delete(m.other, key)
			}
		}
	}
}
