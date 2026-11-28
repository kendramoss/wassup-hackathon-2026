package txstore

import (
	"context"
	"errors"
	"sync"
)

// MemKV is a process-local KV with optimistic transactions: every document
// has a version, a transaction records the versions it read (absent counts as
// version 0) and the collections it queried, and commits only if none of them
// changed in the meantime; otherwise it runs again. That is the semantics the
// Store relies on from Firestore, so the same tests exercise real conflicts.
//
// It is for development and single-process use. Its contents vanish with the
// process, so the server refuses it on Cloud Run and next to a persistent
// case store.
type MemKV struct {
	mu   sync.Mutex
	cols map[string]map[string]*memDoc
	cver map[string]uint64 // bumped by every write to a collection (phantom protection for queries)

	// tests only (see memkv_hooks_test.go)
	abortNext   int
	failNext    error
	attempts    int
	failDeletes bool
}

type memDoc struct {
	doc Doc
	ver uint64
}

// NewMemKV returns an empty store.
func NewMemKV() *MemKV {
	return &MemKV{cols: map[string]map[string]*memDoc{}, cver: map[string]uint64{}}
}

var errAbort = errors.New("txstore: attempt invalidated")

const maxTxAttempts = 25

func copyDoc(d Doc) Doc {
	out := make(Doc, len(d))
	for k, v := range d {
		out[k] = v
	}
	return out
}

type memTx struct {
	m      *MemKV
	reads  map[[2]string]uint64 // (col, id) -> version seen
	scans  map[string]uint64    // col -> collection version seen
	writes []memWrite
	wrote  bool
}

type memWrite struct {
	col, id string
	doc     Doc // nil: delete
}

var errReadAfterWrite = errors.New("txstore: all reads must come before the first write")

func (m *MemKV) docLocked(col, id string) (*memDoc, bool) {
	d, ok := m.cols[col][id]
	return d, ok
}

func (t *memTx) Get(col, id string) (Doc, bool, error) {
	if t.wrote {
		return nil, false, errReadAfterWrite
	}
	t.m.mu.Lock()
	defer t.m.mu.Unlock()
	d, ok := t.m.docLocked(col, id)
	k := [2]string{col, id}
	if !ok {
		if _, seen := t.reads[k]; !seen {
			t.reads[k] = 0
		}
		return nil, false, nil
	}
	if _, seen := t.reads[k]; !seen {
		t.reads[k] = d.ver
	}
	return copyDoc(d.doc), true, nil
}

func (t *memTx) Find(col, field string, value any) ([]Item, error) {
	if t.wrote {
		return nil, errReadAfterWrite
	}
	t.m.mu.Lock()
	defer t.m.mu.Unlock()
	if _, seen := t.scans[col]; !seen {
		t.scans[col] = t.m.cver[col]
	}
	var out []Item
	for id, d := range t.m.cols[col] {
		if d.doc[field] == value {
			out = append(out, Item{ID: id, Doc: copyDoc(d.doc)})
		}
	}
	return out, nil
}

func (t *memTx) Set(col, id string, d Doc) error {
	t.wrote = true
	t.writes = append(t.writes, memWrite{col: col, id: id, doc: copyDoc(d)})
	return nil
}

func (t *memTx) Delete(col, id string) error {
	t.wrote = true
	t.writes = append(t.writes, memWrite{col: col, id: id})
	return nil
}

func (m *MemKV) commit(t *memTx) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.attempts++
	if m.abortNext > 0 {
		m.abortNext--
		return errAbort
	}
	for k, ver := range t.reads {
		cur := uint64(0)
		if d, ok := m.docLocked(k[0], k[1]); ok {
			cur = d.ver
		}
		if cur != ver {
			return errAbort
		}
	}
	for col, ver := range t.scans {
		if m.cver[col] != ver {
			return errAbort
		}
	}
	for _, w := range t.writes {
		if m.cols[w.col] == nil {
			m.cols[w.col] = map[string]*memDoc{}
		}
		m.cver[w.col]++
		cur := m.cols[w.col][w.id]
		if w.doc == nil {
			delete(m.cols[w.col], w.id)
			continue
		}
		next := uint64(1)
		if cur != nil {
			next = cur.ver + 1
		}
		m.cols[w.col][w.id] = &memDoc{doc: w.doc, ver: next}
	}
	return nil
}

// RunTx implements KV.
func (m *MemKV) RunTx(ctx context.Context, fn func(Tx) error) error {
	for attempt := 0; attempt < maxTxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := m.takeFailure(); err != nil {
			return err
		}
		t := &memTx{m: m, reads: map[[2]string]uint64{}, scans: map[string]uint64{}}
		if err := fn(t); err != nil {
			return err
		}
		switch err := m.commit(t); {
		case err == nil:
			return nil
		case errors.Is(err, errAbort):
			continue
		default:
			return err
		}
	}
	return ErrContended
}

func (m *MemKV) takeFailure() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failNext != nil {
		e := m.failNext
		m.failNext = nil
		return e
	}
	return nil
}

// Get implements KV.
func (m *MemKV) Get(_ context.Context, col, id string) (Doc, bool, error) {
	if err := m.takeFailure(); err != nil {
		return nil, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.docLocked(col, id)
	if !ok {
		return nil, false, nil
	}
	return copyDoc(d.doc), true, nil
}

// Find implements KV.
func (m *MemKV) Find(_ context.Context, col, field string, value any, limit int) ([]Item, error) {
	if err := m.takeFailure(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Item
	for id, d := range m.cols[col] {
		if d.doc[field] == value {
			out = append(out, Item{ID: id, Doc: copyDoc(d.doc)})
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// FindLE implements KV.
func (m *MemKV) FindLE(_ context.Context, col, field string, max int64, limit int) ([]Item, error) {
	if err := m.takeFailure(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Item
	for id, d := range m.cols[col] {
		if v, ok := d.doc[field].(int64); ok && v <= max {
			out = append(out, Item{ID: id, Doc: copyDoc(d.doc)})
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// DeleteMany implements KV.
func (m *MemKV) DeleteMany(_ context.Context, col string, ids []string) error {
	if err := m.takeFailure(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failDeletes {
		return errors.New("txstore: injected delete failure")
	}
	for _, id := range ids {
		if _, ok := m.cols[col][id]; ok {
			delete(m.cols[col], id)
			m.cver[col]++
		}
	}
	return nil
}

var _ KV = (*MemKV)(nil)

// Len is the number of documents in col.
func (m *MemKV) Len(col string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.cols[col])
}

// FailOnce makes the next call fail with err (outage tests of callers that run
// over a MemKV).
func (m *MemKV) FailOnce(err error) {
	m.mu.Lock()
	m.failNext = err
	m.mu.Unlock()
}
