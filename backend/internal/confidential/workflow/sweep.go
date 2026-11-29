package workflow

import (
	"context"
	"errors"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// SetPendingCleanup is a composition-only hook, set before serving traffic.
func (a *Authority) SetPendingCleanup(drop func(context.Context, string, string) error) {
	a.cleanup = drop
}

// FinishDeletion removes value-free source references after context deletion.
// The root tombstone is permanent and is never removed.
func (a *Authority) FinishDeletion(ctx context.Context, caseID string) error {
	for _, collection := range []string{heads, uploads} {
		for {
			items, err := a.kv.Find(ctx, collection, "case", caseID, 100)
			if err != nil {
				return err
			}
			if len(items) == 0 {
				break
			}
			ids := make([]string, len(items))
			for i, item := range items {
				ids[i] = item.ID
			}
			if err = a.kv.DeleteMany(ctx, collection, ids); err != nil {
				return err
			}
		}
	}
	return nil
}

// SweepExpiredPending is bounded by limit and the caller's deadline. It never
// removes contexts of a source whose real case has been committed.
func (a *Authority) SweepExpiredPending(ctx context.Context, limit int) (int, error) {
	if a.cleanup == nil {
		return 0, confidential.ErrDenied
	}
	if limit < 1 || limit > 100 {
		limit = 100
	}
	expiredUploads, err := a.kv.FindLE(ctx, uploads, "expires", a.now().UnixNano(), limit)
	if err != nil {
		return 0, err
	}
	if len(expiredUploads) > 0 {
		ids := make([]string, len(expiredUploads))
		for i, item := range expiredUploads {
			ids[i] = item.ID
		}
		if err = a.kv.DeleteMany(ctx, uploads, ids); err != nil {
			return 0, err
		}
	}
	items, err := a.kv.FindLE(ctx, heads, "gc_after_ns", a.now().UnixNano(), limit)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, item := range items {
		d := item.Doc
		if d["pending"] != true {
			continue
		}
		caseID, ok := d["case"].(string)
		if !ok {
			return n, confidential.ErrStale
		}
		tenant, ok := d["tenant"].(string)
		if !ok {
			return n, confidential.ErrStale
		}
		_, err := a.headers.PrivacyHeader(ctx, caseID)
		if err == nil {
			if err = a.kv.RunTx(ctx, func(tx txstore.Tx) error {
				current, found, e := tx.Get(heads, item.ID)
				if e != nil || !found {
					return e
				}
				if current["version"] != d["version"] || current["expires"] != d["expires"] {
					return nil
				}
				current["gc_after_ns"] = int64(9223372036854775807)
				return tx.Set(heads, item.ID, current)
			}); err != nil {
				return n, err
			}
			continue
		}
		if !errors.Is(err, store.ErrNotFound) {
			return n, err
		}
		claimed, e := a.claimExpiredPending(ctx, item.ID, d)
		if e != nil {
			return n, e
		}
		if !claimed {
			continue
		}
		if err = a.cleanup(ctx, tenant, caseID); err != nil {
			return n, err
		}
		if err = a.FinishDeletion(ctx, caseID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
