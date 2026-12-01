package store

import (
	"context"
	"errors"
	"fmt"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
)

// firestoreTxAttempts bounds the transaction retries the SDK makes when a
// concurrent commit invalidates one.
const firestoreTxAttempts = 10

// PrivacyKV is the Firestore implementation of txstore.KV: the shared runtime
// store of sealed privacy contexts, leases and deletion tombstones. Its
// transactions are Firestore transactions: reads and writes of one RunTx
// commit atomically or not at all, and a concurrent commit to anything the
// transaction read makes Firestore run it again.
type PrivacyKV struct{ client *firestore.Client }

// PrivacyKV returns the privacy KV on the same client.
func (f *Firestore) PrivacyKV() *PrivacyKV { return &PrivacyKV{client: f.client} }

var _ txstore.KV = (*PrivacyKV)(nil)

type fsTx struct {
	c  *firestore.Client
	tx *firestore.Transaction
}

func (t fsTx) Get(col, id string) (txstore.Doc, bool, error) {
	snap, err := t.tx.Get(t.c.Collection(col).Doc(id))
	if status.Code(err) == codes.NotFound {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return txstore.Doc(snap.Data()), true, nil
}

func (t fsTx) Find(col, field string, value any) ([]txstore.Item, error) {
	return collect(t.tx.Documents(t.c.Collection(col).Where(field, "==", value)))
}

func (t fsTx) Set(col, id string, d txstore.Doc) error {
	return t.tx.Set(t.c.Collection(col).Doc(id), map[string]any(d))
}

func (t fsTx) Delete(col, id string) error { return t.tx.Delete(t.c.Collection(col).Doc(id)) }

func collect(it *firestore.DocumentIterator) ([]txstore.Item, error) {
	defer it.Stop()
	var out []txstore.Item
	for {
		snap, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, txstore.Item{ID: snap.Ref.ID, Doc: txstore.Doc(snap.Data())})
	}
}

// RunTx implements txstore.KV.
func (k *PrivacyKV) RunTx(ctx context.Context, fn func(txstore.Tx) error) error {
	err := k.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		return fn(fsTx{c: k.client, tx: tx})
	}, firestore.MaxAttempts(firestoreTxAttempts))
	if status.Code(err) == codes.Aborted {
		return txstore.ErrContended
	}
	return err
}

// Get implements txstore.KV.
func (k *PrivacyKV) Get(ctx context.Context, col, id string) (txstore.Doc, bool, error) {
	snap, err := k.client.Collection(col).Doc(id).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return txstore.Doc(snap.Data()), true, nil
}

// Find implements txstore.KV.
func (k *PrivacyKV) Find(ctx context.Context, col, field string, value any, limit int) ([]txstore.Item, error) {
	return collect(k.client.Collection(col).Where(field, "==", value).Limit(limit).Documents(ctx))
}

// FindLE implements txstore.KV.
func (k *PrivacyKV) FindLE(ctx context.Context, col, field string, max int64, limit int) ([]txstore.Item, error) {
	return collect(k.client.Collection(col).Where(field, "<=", max).Limit(limit).Documents(ctx))
}

// DeleteMany implements txstore.KV with bounded write-only transactions;
// deleting a missing document succeeds.
func (k *PrivacyKV) DeleteMany(ctx context.Context, col string, ids []string) error {
	const perBatch = 400
	for len(ids) > 0 {
		n := min(perBatch, len(ids))
		if err := k.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
			for _, id := range ids[:n] {
				if err := tx.Delete(k.client.Collection(col).Doc(id)); err != nil {
					return err
				}
			}
			return nil
		}, firestore.MaxAttempts(firestoreTxAttempts)); err != nil {
			return fmt.Errorf("store: delete privacy documents: %w", err)
		}
		ids = ids[n:]
	}
	return nil
}
