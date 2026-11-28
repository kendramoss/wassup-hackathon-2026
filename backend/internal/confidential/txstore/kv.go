// Package txstore is the production confidential.Store. It holds sealed
// contexts, leases and deletion tombstones in a small transactional document
// store (KV) and implements the Store contract on top of real read-modify-
// write transactions, not on locks of its own:
//
//   - a context write reads the case tombstone and the stored revision and
//     writes the new revision in ONE transaction, so two writers cannot both
//     win and a deleted case cannot be written;
//   - a lease is written in the same kind of transaction that read the
//     context and the tombstone, so a lease can never be created for a
//     context that a concurrent deletion removed;
//   - DeleteCase commits the tombstone first (the logical, atomic step: every
//     later read, write and lease fails) and then removes the documents in
//     bounded batches (the physical step, resumable and idempotent).
//
// Two KV implementations exist: the Firestore one in package store (Cloud Run
// and any Firestore-backed deployment) and MemKV here, a process-local
// optimistic-concurrency store for development, which the server refuses on
// Cloud Run.
package txstore

import (
	"context"
	"errors"
)

// Doc is one stored document. Values are strings, int64, bool or
// time.Time-free scalars so every KV can persist them unchanged.
type Doc map[string]any

// Item is a document with its ID, as a query returns it.
type Item struct {
	ID  string
	Doc Doc
}

// Tx is one attempt of a transaction. All reads must come before the first
// write (the Firestore rule, enforced by MemKV too). Reads see committed state
// only.
type Tx interface {
	Get(col, id string) (Doc, bool, error)
	// Find returns the documents of col whose field equals value.
	Find(col, field string, value any) ([]Item, error)
	Set(col, id string, d Doc) error
	Delete(col, id string) error
}

// KV is the transactional document store a Store runs on.
type KV interface {
	// RunTx runs fn atomically. fn may run more than once (it is retried when
	// a concurrent commit invalidates what it read), so it must not have side
	// effects outside Tx. An error from fn is returned unchanged and nothing
	// is written. Persistent contention returns ErrContended.
	RunTx(ctx context.Context, fn func(Tx) error) error
	Get(ctx context.Context, col, id string) (Doc, bool, error)
	Find(ctx context.Context, col, field string, value any, limit int) ([]Item, error)
	// FindLE returns documents whose int64 field is at most max.
	FindLE(ctx context.Context, col, field string, max int64, limit int) ([]Item, error)
	// DeleteMany removes the documents; a missing one is not an error.
	DeleteMany(ctx context.Context, col string, ids []string) error
}

// ErrContended is returned by RunTx when retries did not find a quiet moment.
var ErrContended = errors.New("txstore: transaction contended")
