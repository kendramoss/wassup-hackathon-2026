package enforce

import (
	"context"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// Memo is a bounded in-process cache whose entries are isolated by operation
// scope and audience. It is the scoped replacement for the in-memory caches
// that sit in front of a model client and so are hit before the raw guard:
// near-miss and scope-reader answers, plan-flight joins and idempotency
// replays, and stream/SSE replay state.
//
//   - Keys are HMACs under the privacy key of (scope namespace, audience,
//     the caller's key): a client-chosen idempotency key or a content hash
//     never appears in memory as such, and one tenant, case, source version,
//     policy version or audience cannot see another's entry.
//   - Every hit re-validates the operation (authorization, policy, source
//     version, deletion).
//   - Without a trusted operation Get misses and Put stores nothing.
//   - A human-audience entry is stored only for a human or model operation
//     that asked for AudienceHuman, and is never returned to AudienceModel.
type Memo struct {
	rt  *Runtime
	ttl time.Duration
	max int
	now func() time.Time

	mu    sync.Mutex
	items map[string]memoItem
	order []string
}

type memoItem struct {
	v       any
	expires time.Time
}

// NewMemo returns a cache of at most max entries, each kept ttl.
func (rt *Runtime) NewMemo(role string, max int, ttl time.Duration) *Memo {
	rt.mark("cache:" + role)
	return &Memo{rt: rt, ttl: ttl, max: max, now: rt.now, items: map[string]memoItem{}}
}

func (m *Memo) slot(ctx context.Context, a Audience, key string) (string, error) {
	op, ok := OperationFrom(ctx)
	if !ok || op.rt != m.rt || op.rt.svc == nil {
		return "", errNoOperation
	}
	if op.purpose == confidential.PurposePublicQuery {
		return "", errPurpose
	}
	if a != AudienceModel && a != AudienceHuman {
		return "", errPurpose
	}
	if _, err := op.validate(ctx, false); err != nil {
		return "", err
	}
	return op.rt.cacheKey(op.Scope(), "memo", a, key), nil
}

// Get returns a cached value for the operation in ctx.
func (m *Memo) Get(ctx context.Context, a Audience, key string) (any, bool) {
	k, err := m.slot(ctx, a, key)
	if err != nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[k]
	if !ok {
		return nil, false
	}
	if !m.now().Before(it.expires) {
		delete(m.items, k)
		return nil, false
	}
	return it.v, true
}

// Put stores v for the operation in ctx. It reports whether it was stored.
func (m *Memo) Put(ctx context.Context, a Audience, key string, v any) bool {
	k, err := m.slot(ctx, a, key)
	if err != nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[k]; !ok {
		m.order = append(m.order, k)
	}
	m.items[k] = memoItem{v: v, expires: m.now().Add(m.ttl)}
	for len(m.order) > m.max {
		delete(m.items, m.order[0])
		m.order = m.order[1:]
	}
	return true
}

// AudienceMemo is a Memo fixed to one audience, for callers that only know a
// Get/Put(ctx, key) shape (for example adcvd.ScopeFirst).
type AudienceMemo struct {
	m *Memo
	a Audience
}

// For returns the memo restricted to audience a.
func (m *Memo) For(a Audience) AudienceMemo { return AudienceMemo{m: m, a: a} }

// Get implements the narrow cache interface.
func (a AudienceMemo) Get(ctx context.Context, key string) (any, bool) { return a.m.Get(ctx, a.a, key) }

// Put implements the narrow cache interface.
func (a AudienceMemo) Put(ctx context.Context, key string, v any) { a.m.Put(ctx, a.a, key, v) }
