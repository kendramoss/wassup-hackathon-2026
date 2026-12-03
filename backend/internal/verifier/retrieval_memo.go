package verifier

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

// A retrieval memo remembers search and read results for one plan search.
// It lives on the context, so it cannot be seen by another request, case or
// tenant. A miss still calls the inner searcher, which is where the privacy
// guard decides what may leave the process.
type retrievalMemoKey struct{}

// WithRetrievalMemo attaches an empty memo to ctx. A context that already
// has one is returned as it is, so a nested search keeps the outer scope.
func WithRetrievalMemo(ctx context.Context) context.Context {
	if ctx.Value(retrievalMemoKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, retrievalMemoKey{}, newRetrievalMemo())
}

func memoFrom(ctx context.Context) *retrievalMemo {
	m, _ := ctx.Value(retrievalMemoKey{}).(*retrievalMemo)
	return m
}

// Memo wraps inner so calls made with WithRetrievalMemo share results.
// Without that context every call goes to inner. Wrapping nil or an
// existing memo returns the value unchanged.
func Memo(inner Searcher) Searcher {
	if inner == nil {
		return nil
	}
	if _, ok := inner.(memoSearcher); ok {
		return inner
	}
	return memoSearcher{inner: inner}
}

type memoSearcher struct{ inner Searcher }

func (s memoSearcher) Search(ctx context.Context, query string, before time.Time, exclude map[string]bool) ([]Hit, error) {
	m := memoFrom(ctx)
	if m == nil {
		return s.inner.Search(ctx, query, before, exclude)
	}
	key := "s\n" + strings.TrimSpace(query) + "\n" + boundKey(before, exclude)
	return m.rememberSearch(ctx, key, func() ([]Hit, error) {
		return s.inner.Search(ctx, query, before, exclude)
	})
}

func (s memoSearcher) Read(ctx context.Context, id string, before time.Time, exclude map[string]bool) (string, error) {
	m := memoFrom(ctx)
	if m == nil {
		return s.inner.Read(ctx, id, before, exclude)
	}
	key := "r\n" + strings.TrimSpace(id) + "\n" + boundKey(before, exclude)
	return m.rememberRead(ctx, key, func() (string, error) {
		return s.inner.Read(ctx, id, before, exclude)
	})
}

// boundKey distinguishes the date window and the excluded rulings. The same
// words searched for another case, or with another ruling hidden, must not
// reuse this answer.
func boundKey(before time.Time, exclude map[string]bool) string {
	ids := make([]string, 0, len(exclude))
	for id, on := range exclude {
		if on {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	when := ""
	if !before.IsZero() {
		when = before.UTC().Format(time.RFC3339Nano)
	}
	return when + "\n" + strings.Join(ids, ",")
}

type retrievalMemo struct {
	mu     sync.Mutex
	search map[string][]Hit
	read   map[string]string
	flight map[string]*memoCall
}

type memoCall struct {
	done chan struct{}
	hits []Hit
	text string
	err  error
	ok   bool
}

func newRetrievalMemo() *retrievalMemo {
	return &retrievalMemo{
		search: map[string][]Hit{},
		read:   map[string]string{},
		flight: map[string]*memoCall{},
	}
}

func (m *retrievalMemo) rememberSearch(ctx context.Context, key string, fn func() ([]Hit, error)) ([]Hit, error) {
	m.mu.Lock()
	if hits, ok := m.search[key]; ok {
		m.mu.Unlock()
		return cloneHits(hits), nil
	}
	if c, ok := m.flight[key]; ok {
		m.mu.Unlock()
		select {
		case <-c.done:
			if c.ok {
				return cloneHits(c.hits), nil
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return m.rememberSearch(ctx, key, fn)
	}
	c := &memoCall{done: make(chan struct{})}
	m.flight[key] = c
	m.mu.Unlock()

	hits, err := fn()
	c.hits, c.err, c.ok = cloneHits(hits), err, err == nil
	m.mu.Lock()
	delete(m.flight, key)
	if c.ok {
		m.search[key] = c.hits
	}
	m.mu.Unlock()
	close(c.done)
	return cloneHits(hits), err
}

func (m *retrievalMemo) rememberRead(ctx context.Context, key string, fn func() (string, error)) (string, error) {
	m.mu.Lock()
	if text, ok := m.read[key]; ok {
		m.mu.Unlock()
		return text, nil
	}
	if c, ok := m.flight[key]; ok {
		m.mu.Unlock()
		select {
		case <-c.done:
			if c.ok {
				return c.text, nil
			}
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return m.rememberRead(ctx, key, fn)
	}
	c := &memoCall{done: make(chan struct{})}
	m.flight[key] = c
	m.mu.Unlock()

	text, err := fn()
	c.text, c.err, c.ok = text, err, err == nil
	m.mu.Lock()
	delete(m.flight, key)
	if c.ok {
		m.read[key] = text
	}
	m.mu.Unlock()
	close(c.done)
	return text, err
}

func cloneHits(in []Hit) []Hit {
	if in == nil {
		return nil
	}
	return append([]Hit(nil), in...)
}
