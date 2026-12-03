package verifier

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type countSearch struct {
	mu      sync.Mutex
	searchN int
	readN   int
	block   chan struct{}
	fail    bool
	hits    []Hit
	text    string
}

func (s *countSearch) Search(ctx context.Context, query string, before time.Time, exclude map[string]bool) ([]Hit, error) {
	s.mu.Lock()
	s.searchN++
	fail, hits := s.fail, append([]Hit(nil), s.hits...)
	s.mu.Unlock()
	if s.block != nil {
		select {
		case <-s.block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if fail {
		return nil, errors.New("search down")
	}
	return hits, nil
}

func (s *countSearch) Read(context.Context, string, time.Time, map[string]bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readN++
	if s.fail {
		return "", errors.New("read down")
	}
	return s.text, nil
}

func (s *countSearch) searches() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.searchN
}

func TestRetrievalMemoIsPerContextAndSkipsRepeats(t *testing.T) {
	inner := &countSearch{hits: []Hit{{ID: "N350085", Subject: "lamp"}}, text: "ruling text"}
	s := Memo(inner)
	before := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	exclude := map[string]bool{"N1": true}
	ctx := WithRetrievalMemo(context.Background())

	a, err := s.Search(ctx, "tub light", before, exclude)
	b, err2 := s.Search(ctx, "tub light", before, exclude)
	if err != nil || err2 != nil || inner.searches() != 1 || len(a) != 1 || b[0].ID != "N350085" {
		t.Fatalf("repeat search: n=%d a=%v b=%v %v %v", inner.searches(), a, b, err, err2)
	}
	// A caller mutating the returned slice must not change the stored copy.
	a[0].ID = "changed"
	c, _ := s.Search(ctx, "tub light", before, exclude)
	if c[0].ID != "N350085" || inner.searches() != 1 {
		t.Fatalf("stored hit mutated: %+v n=%d", c, inner.searches())
	}
	if _, err := s.Search(ctx, "other", before, exclude); err != nil || inner.searches() != 2 {
		t.Fatalf("different query should search again: n=%d %v", inner.searches(), err)
	}
	if _, err := s.Search(ctx, "tub light", before.Add(time.Hour), exclude); err != nil || inner.searches() != 3 {
		t.Fatalf("different bound should search again: n=%d %v", inner.searches(), err)
	}
	if _, err := s.Search(ctx, "tub light", before, map[string]bool{"N2": true}); err != nil || inner.searches() != 4 {
		t.Fatalf("different exclusions should search again: n=%d %v", inner.searches(), err)
	}

	text, err := s.Read(ctx, "N350085", before, exclude)
	text2, err2 := s.Read(ctx, "N350085", before, exclude)
	if err != nil || err2 != nil || text != "ruling text" || text2 != text || inner.readN != 1 {
		t.Fatalf("repeat read: n=%d %q %q %v %v", inner.readN, text, text2, err, err2)
	}

	other := WithRetrievalMemo(context.Background())
	if _, err := s.Search(other, "tub light", before, exclude); err != nil || inner.searches() != 5 {
		t.Fatalf("another plan search must not reuse the memo: n=%d %v", inner.searches(), err)
	}
	if _, err := s.Search(context.Background(), "tub light", before, exclude); err != nil || inner.searches() != 6 {
		t.Fatalf("no memo must always search: n=%d %v", inner.searches(), err)
	}
}

func TestRetrievalMemoDoesNotKeepFailures(t *testing.T) {
	inner := &countSearch{fail: true}
	s := Memo(inner)
	ctx := WithRetrievalMemo(context.Background())
	before := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	if _, err := s.Search(ctx, "q", before, nil); err == nil {
		t.Fatal("expected search error")
	}
	inner.fail = false
	inner.hits = []Hit{{ID: "H1"}}
	hits, err := s.Search(ctx, "q", before, nil)
	if err != nil || len(hits) != 1 || inner.searches() != 2 {
		t.Fatalf("failed search was cached: n=%d hits=%v %v", inner.searches(), hits, err)
	}
}

func TestRetrievalMemoSingleflight(t *testing.T) {
	block := make(chan struct{})
	inner := &countSearch{block: block, hits: []Hit{{ID: "N350085"}}}
	s := Memo(inner)
	ctx := WithRetrievalMemo(context.Background())
	before := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	var calls atomic.Int32
	errCh := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hits, err := s.Search(ctx, "same", before, nil)
			if err != nil || len(hits) != 1 {
				errCh <- errors.New("bad result")
				return
			}
			calls.Add(1)
		}()
	}
	// Both callers are inside Search, blocked on the one inner call.
	deadline := time.Now().Add(2 * time.Second)
	for inner.searches() < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if inner.searches() != 1 {
		t.Fatalf("singleflight started %d searches", inner.searches())
	}
	close(block)
	wg.Wait()
	if calls.Load() != 2 || inner.searches() != 1 {
		t.Fatalf("calls=%d searches=%d", calls.Load(), inner.searches())
	}
	select {
	case err := <-errCh:
		t.Fatal(err)
	default:
	}
}

func TestMemoWrapsOnceAndAcceptsNil(t *testing.T) {
	if Memo(nil) != nil {
		t.Fatal("nil searcher")
	}
	inner := &countSearch{}
	once := Memo(inner)
	if Memo(once) != once {
		t.Fatal("memo wrapped twice")
	}
}
