package txstore

import (
	"context"
	"encoding/json"
	"sort"
)

type fileTx struct {
	state  *fileState
	writes []memWrite
	wrote  bool
}

func (t *fileTx) Get(col, id string) (Doc, bool, error) {
	if t.wrote {
		return nil, false, errReadAfterWrite
	}
	if !fileID(col) || !fileID(id) {
		return nil, false, ErrFileState
	}
	d, ok := t.state.Collections[col][id]
	return copyDoc(d), ok, nil
}
func (t *fileTx) Find(col, field string, value any) ([]Item, error) {
	if t.wrote {
		return nil, errReadAfterWrite
	}
	if !fileID(col) || !fileID(field) {
		return nil, ErrFileState
	}
	return fileMatches(t.state, col, field, value, false, 0), nil
}
func (t *fileTx) Set(col, id string, d Doc) error {
	if !fileID(col) || !fileID(id) || d == nil {
		return ErrFileState
	}
	for field, value := range d {
		if !fileID(field) {
			return ErrFileState
		}
		switch value.(type) {
		case string, int64, bool:
		default:
			return ErrFileState
		}
	}
	b, err := json.Marshal(d)
	if err != nil || len(b) > 4<<20 {
		return ErrFileState
	}
	t.wrote = true
	t.writes = append(t.writes, memWrite{col: col, id: id, doc: copyDoc(d)})
	return nil
}
func (t *fileTx) Delete(col, id string) error {
	if !fileID(col) || !fileID(id) {
		return ErrFileState
	}
	t.wrote = true
	t.writes = append(t.writes, memWrite{col: col, id: id})
	return nil
}
func (k *FileKV) RunTx(ctx context.Context, fn func(Tx) error) error {
	return k.withState(ctx, true, func(state *fileState) error {
		t := &fileTx{state: state}
		if err := fn(t); err != nil {
			return err
		}
		for _, w := range t.writes {
			if w.doc == nil {
				delete(state.Collections[w.col], w.id)
				continue
			}
			if state.Collections[w.col] == nil {
				state.Collections[w.col] = map[string]Doc{}
			}
			state.Collections[w.col][w.id] = w.doc
		}
		count := 0
		for _, docs := range state.Collections {
			count += len(docs)
		}
		if count > maxFileKVDocuments {
			return ErrFileState
		}
		return nil
	})
}
func (k *FileKV) Get(ctx context.Context, col, id string) (Doc, bool, error) {
	var d Doc
	var ok bool
	err := k.withState(ctx, false, func(state *fileState) error {
		var err error
		d, ok, err = (&fileTx{state: state}).Get(col, id)
		return err
	})
	return d, ok, err
}
func (k *FileKV) Find(ctx context.Context, col, field string, value any, limit int) ([]Item, error) {
	var out []Item
	err := k.withState(ctx, false, func(state *fileState) error {
		if !fileID(col) || !fileID(field) {
			return ErrFileState
		}
		out = fileMatches(state, col, field, value, false, limit)
		return nil
	})
	return out, err
}
func (k *FileKV) FindLE(ctx context.Context, col, field string, max int64, limit int) ([]Item, error) {
	var out []Item
	err := k.withState(ctx, false, func(state *fileState) error {
		if !fileID(col) || !fileID(field) {
			return ErrFileState
		}
		out = fileMatches(state, col, field, max, true, limit)
		return nil
	})
	return out, err
}
func fileMatches(state *fileState, col, field string, value any, le bool, limit int) []Item {
	ids := make([]string, 0, len(state.Collections[col]))
	for id := range state.Collections[col] {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []Item
	for _, id := range ids {
		d := state.Collections[col][id]
		match := d[field] == value
		if le {
			n, ok := d[field].(int64)
			match = ok && n <= value.(int64)
		}
		if match {
			out = append(out, Item{ID: id, Doc: copyDoc(d)})
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out
}
func (k *FileKV) DeleteMany(ctx context.Context, col string, ids []string) error {
	return k.RunTx(ctx, func(tx Tx) error {
		for _, id := range ids {
			if err := tx.Delete(col, id); err != nil {
				return err
			}
		}
		return nil
	})
}

var _ KV = (*FileKV)(nil)
