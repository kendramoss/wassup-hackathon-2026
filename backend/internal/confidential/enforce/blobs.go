package enforce

import (
	"context"
	"strings"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/blob"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// ScopedBlobs wraps a blob.Store used as a cache (engine predictions,
// verifier verdicts, near-miss advice). It is a composition-time decorator, so
// the verified engine and verifier caches keep their own acceptance logic and
// need no change: they already call Get/Put(ctx, key) before anything else.
//
//   - Scope: the operation bound to ctx names tenant, case, source version
//     and policy version; the store key becomes an HMAC of (store name, that
//     namespace, the caller's key), so an unsalted content hash never reaches
//     storage and one scope can never address another's entry. An old raw
//     entry (a plain content-hash key, stored before this release) has a
//     different key and therefore can never satisfy a read.
//   - Encryption: the value is sealed with a key derived from the dedicated
//     privacy key and bound to the namespace and storage key, so a copied
//     blob does not open elsewhere. A rotation or any open failure is a miss.
//   - Currency: every hit re-validates the operation (authorization, policy,
//     source version, deletion); a deleted or stale case misses at once.
//   - No operation, a human-audience operation or a public operation: the
//     store returns an error and caches nothing (fail closed).
//
// Entries for model-facing, sanitized values only. Human payloads belong in
// Memo with AudienceHuman, never here.
func (rt *Runtime) ScopedBlobs(inner blob.Store, name string) blob.Store {
	rt.mark("cache:" + name)
	return &scopedBlobs{rt: rt, inner: inner, name: name}
}

type scopedBlobs struct {
	rt    *Runtime
	inner blob.Store
	name  string
}

func (b *scopedBlobs) slot(ctx context.Context, key string, write bool) (storageKey, aad string, err error) {
	op, ok := OperationFrom(ctx)
	if !ok || op.rt != b.rt {
		return "", "", errNoOperation
	}
	if op.purpose != confidential.PurposeCustomerWorkflow && op.purpose != confidential.PurposeMCPModel {
		return "", "", errPurpose
	}
	if _, err := op.validate(ctx, write); err != nil {
		return "", "", err
	}
	storageKey = "sc1_" + strings.TrimPrefix(b.rt.cacheKey(op.Scope(), "blob:"+b.name, AudienceModel, key), "ck1_")
	return storageKey, scopeNamespace(op.Scope()) + "\x00" + b.name + "\x00" + storageKey, nil
}

// Get implements blob.Store.
func (b *scopedBlobs) Get(ctx context.Context, key string) ([]byte, bool, error) {
	sk, aad, err := b.slot(ctx, key, false)
	if err != nil {
		return nil, false, err
	}
	raw, ok, err := b.inner.Get(ctx, sk)
	if err != nil || !ok {
		return nil, false, err
	}
	plain, err := b.rt.sealer.Open(string(raw), aad)
	if err != nil {
		return nil, false, nil
	}
	return []byte(plain), true, nil
}

// Put implements blob.Store. A write forces full validation (never the read
// window), and validates again AFTER the write: validation followed by a write
// to an unrelated store cannot be one transaction, so a deletion that lands in
// between is caught by the second check, the entry is removed when the store
// can delete, and the error is reported. If removal is impossible the entry is
// still unreachable: its key lives in the deleted scope's namespace and every
// Get validates the case first, so nothing can read it back; it is orphaned
// sealed data that the case purger (or a later sweep) removes physically.
func (b *scopedBlobs) Put(ctx context.Context, key string, v []byte) error {
	sk, aad, err := b.slot(ctx, key, true)
	if err != nil {
		return err
	}
	sealed, err := b.rt.sealer.Seal(string(v), aad)
	if err != nil {
		return blocked("invalid_policy_or_key", "cache sealing failed", confidential.ErrInvalidKey)
	}
	if err := b.inner.Put(ctx, sk, []byte(sealed)); err != nil {
		return err
	}
	op, _ := OperationFrom(ctx)
	if _, err := op.validate(ctx, true); err != nil {
		if d, ok := b.inner.(blob.Deleter); ok {
			rm, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = d.Delete(rm, sk)
		}
		return err
	}
	return nil
}
