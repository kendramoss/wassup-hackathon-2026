package txstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// Collections the store uses. They hold sealed or value-free data only.
const (
	ColContexts   = "privacy_contexts"
	ColLeases     = "privacy_leases"
	ColTombstones = "privacy_tombstones"
	ColProbe      = "privacy_probe"
)

const batch = 400

// Store implements confidential.Store on a KV.
type Store struct{ kv KV }

// New returns a Store over kv.
func New(kv KV) (*Store, error) {
	if kv == nil {
		return nil, errors.New("txstore: a transactional store is required")
	}
	return &Store{kv: Memoized(kv)}, nil
}

var _ confidential.Store = (*Store)(nil)

func hashParts(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(strconv.Itoa(len(p))))
		h.Write([]byte{':'})
		h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func caseKey(tenant, caseID string) string { return hashParts("case", tenant, caseID) }

func ctxID(s confidential.Scope) string {
	return hashParts("ctx", s.Tenant, s.Case, s.Source, strconv.FormatUint(s.SourceVersion, 10), s.Policy.ID, strconv.FormatUint(uint64(s.Policy.Version), 10))
}

func leaseID(id string) string { return hashParts("lease", id) }

func str(d Doc, k string) (string, error) {
	v, ok := d[k].(string)
	if !ok {
		return "", errCorrupt
	}
	return v, nil
}

func num(d Doc, k string) (int64, error) {
	v, ok := d[k].(int64)
	if !ok {
		return 0, errCorrupt
	}
	return v, nil
}

var errCorrupt = errors.New("txstore: stored document is malformed")

func scopeDoc(s confidential.Scope) Doc {
	return Doc{
		"tenant": s.Tenant, "case": s.Case, "case_key": caseKey(s.Tenant, s.Case), "source": s.Source,
		"source_version": int64(s.SourceVersion), "policy_id": s.Policy.ID, "policy_version": int64(s.Policy.Version),
	}
}

func scopeOf(d Doc) (confidential.Scope, error) {
	var s confidential.Scope
	var err error
	if s.Tenant, err = str(d, "tenant"); err != nil {
		return s, err
	}
	if s.Case, err = str(d, "case"); err != nil {
		return s, err
	}
	if s.Source, err = str(d, "source"); err != nil {
		return s, err
	}
	sv, err := num(d, "source_version")
	if err != nil {
		return s, err
	}
	if s.Policy.ID, err = str(d, "policy_id"); err != nil {
		return s, err
	}
	pv, err := num(d, "policy_version")
	if err != nil {
		return s, err
	}
	s.SourceVersion, s.Policy.Version = uint64(sv), uint32(pv)
	return s, nil
}

func recordOf(d Doc) (confidential.Record, error) {
	s, err := scopeOf(d)
	if err != nil {
		return confidential.Record{}, err
	}
	rev, err := num(d, "revision")
	if err != nil {
		return confidential.Record{}, err
	}
	kid, err := str(d, "key_id")
	if err != nil {
		return confidential.Record{}, err
	}
	sealed, err := str(d, "sealed")
	if err != nil {
		return confidential.Record{}, err
	}
	return confidential.Record{Scope: s, Revision: uint64(rev), KeyID: kid, Sealed: sealed}, nil
}

func revisionOf(d Doc) (uint64, error) {
	r, err := num(d, "revision")
	return uint64(r), err
}

func (s *Store) tombstoned(ctx context.Context, tenant, caseID string) (bool, error) {
	_, ok, err := s.kv.Get(ctx, ColTombstones, caseKey(tenant, caseID))
	return ok, err
}

// GetContext implements confidential.Store.
func (s *Store) GetContext(ctx context.Context, sc confidential.Scope) (confidential.Record, error) {
	type got struct {
		d   Doc
		ok  bool
		err error
	}
	ch := make(chan got, 1)
	go func() {
		d, ok, err := s.kv.Get(ctx, ColContexts, ctxID(sc))
		ch <- got{d, ok, err}
	}()
	dead, err := s.tombstoned(ctx, sc.Tenant, sc.Case)
	c := <-ch
	if err != nil {
		return confidential.Record{}, err
	}
	if dead {
		return confidential.Record{}, confidential.ErrDeleted
	}
	d, ok, err := c.d, c.ok, c.err
	if err != nil {
		return confidential.Record{}, err
	}
	if !ok {
		return confidential.Record{}, confidential.ErrNotFound
	}
	rec, err := recordOf(d)
	if err != nil {
		return confidential.Record{}, err
	}
	if rec.Scope != sc {
		return confidential.Record{}, confidential.ErrNotFound
	}
	return rec, nil
}

// PutContext implements confidential.Store: the tombstone and revision reads
// and the write are one transaction.
func (s *Store) PutContext(ctx context.Context, rec confidential.Record, expect uint64) error {
	id := ctxID(rec.Scope)
	key := caseKey(rec.Scope.Tenant, rec.Scope.Case)
	return s.kv.RunTx(ctx, func(tx Tx) error {
		if _, dead, err := tx.Get(ColTombstones, key); err != nil {
			return err
		} else if dead {
			return confidential.ErrDeleted
		}
		cur, ok, err := tx.Get(ColContexts, id)
		if err != nil {
			return err
		}
		var curRev uint64
		if ok {
			if curRev, err = revisionOf(cur); err != nil {
				return err
			}
		}
		if curRev != expect || rec.Revision != expect+1 {
			return confidential.ErrConflict
		}
		d := scopeDoc(rec.Scope)
		d["revision"], d["key_id"], d["sealed"] = int64(rec.Revision), rec.KeyID, rec.Sealed
		return tx.Set(ColContexts, id, d)
	})
}

// ListCase implements confidential.Store.
func (s *Store) ListCase(ctx context.Context, tenant, caseID string) ([]confidential.Record, error) {
	out, err := Remember(ctx, ColContexts+"\x00list\x00"+caseKey(tenant, caseID), func() ([]confidential.Record, error) {
		return s.listCase(ctx, tenant, caseID)
	})
	return append([]confidential.Record(nil), out...), err
}

func (s *Store) listCase(ctx context.Context, tenant, caseID string) ([]confidential.Record, error) {
	key := caseKey(tenant, caseID)
	var out []confidential.Record
	err := s.kv.RunTx(ctx, func(tx Tx) error {
		out = out[:0]
		if _, dead, err := tx.Get(ColTombstones, key); err != nil {
			return err
		} else if dead {
			return confidential.ErrDeleted
		}
		items, err := tx.Find(ColContexts, "case_key", key)
		if err != nil {
			return err
		}
		for _, it := range items {
			rec, err := recordOf(it.Doc)
			if err != nil {
				return err
			}
			if rec.Scope.Tenant == tenant && rec.Scope.Case == caseID {
				out = append(out, rec)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Scope, out[j].Scope
		if a.SourceVersion != b.SourceVersion {
			return a.SourceVersion < b.SourceVersion
		}
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.Policy.Version < b.Policy.Version
	})
	return out, nil
}

// AcquireLease implements confidential.Store: the context and tombstone reads
// and the lease write are one transaction, so a concurrent DeleteCase either
// commits first (the lease is refused) or conflicts with this transaction
// (which then sees the tombstone).
func (s *Store) AcquireLease(ctx context.Context, l confidential.Lease) error {
	key := caseKey(l.Scope.Tenant, l.Scope.Case)
	return s.kv.RunTx(ctx, func(tx Tx) error {
		if _, dead, err := tx.Get(ColTombstones, key); err != nil {
			return err
		} else if dead {
			return confidential.ErrDeleted
		}
		if _, ok, err := tx.Get(ColContexts, ctxID(l.Scope)); err != nil {
			return err
		} else if !ok {
			return confidential.ErrNotFound
		}
		d := scopeDoc(l.Scope)
		d["id"], d["purpose"], d["subject"] = l.ID, string(l.Purpose), l.Subject
		d["entries"], d["issued_ns"], d["expires_ns"] = int64(l.Entries), l.Issued.UnixNano(), l.Expires.UnixNano()
		return tx.Set(ColLeases, leaseID(l.ID), d)
	})
}

// GetLease implements confidential.Store. A lease of a deleted case is gone
// even if its document has not been physically removed yet.
func (s *Store) GetLease(ctx context.Context, id string) (confidential.Lease, error) {
	d, ok, err := s.kv.Get(ctx, ColLeases, leaseID(id))
	if err != nil {
		return confidential.Lease{}, err
	}
	if !ok {
		return confidential.Lease{}, confidential.ErrNotFound
	}
	sc, err := scopeOf(d)
	if err != nil {
		return confidential.Lease{}, err
	}
	dead, err := s.tombstoned(ctx, sc.Tenant, sc.Case)
	if err != nil {
		return confidential.Lease{}, err
	}
	if dead {
		return confidential.Lease{}, confidential.ErrNotFound
	}
	got, err := str(d, "id")
	if err != nil || got != id {
		return confidential.Lease{}, confidential.ErrNotFound
	}
	purpose, err := str(d, "purpose")
	if err != nil {
		return confidential.Lease{}, err
	}
	subject, err := str(d, "subject")
	if err != nil {
		return confidential.Lease{}, err
	}
	entries, err := num(d, "entries")
	if err != nil {
		return confidential.Lease{}, err
	}
	issued, err := num(d, "issued_ns")
	if err != nil {
		return confidential.Lease{}, err
	}
	expires, err := num(d, "expires_ns")
	if err != nil {
		return confidential.Lease{}, err
	}
	return confidential.Lease{ID: id, Scope: sc, Purpose: confidential.Purpose(purpose), Subject: subject, Entries: int(entries),
		Issued: time.Unix(0, issued).UTC(), Expires: time.Unix(0, expires).UTC()}, nil
}

// DeleteLease implements confidential.Store.
func (s *Store) DeleteLease(ctx context.Context, id string) error {
	return s.kv.DeleteMany(ctx, ColLeases, []string{leaseID(id)})
}

// DeleteExpiredLeases implements confidential.Store.
func (s *Store) DeleteExpiredLeases(ctx context.Context, before time.Time) (int, error) {
	total := 0
	for {
		items, err := s.kv.FindLE(ctx, ColLeases, "expires_ns", before.UnixNano(), batch)
		if err != nil {
			return total, err
		}
		if len(items) == 0 {
			return total, nil
		}
		ids := make([]string, len(items))
		for i, it := range items {
			ids[i] = it.ID
		}
		if err := s.kv.DeleteMany(ctx, ColLeases, ids); err != nil {
			return total, err
		}
		total += len(items)
		if len(items) < batch {
			return total, nil
		}
	}
}

// DeleteCase implements confidential.Store. Step one is the tombstone: one
// transaction that makes the deletion logically complete and atomic. Step two
// removes the documents in batches; if it is interrupted, the case is already
// unreadable and unwritable, and calling DeleteCase again finishes the
// cleanup.
func (s *Store) DeleteCase(ctx context.Context, tenant, caseID string) error {
	key := caseKey(tenant, caseID)
	err := s.kv.RunTx(ctx, func(tx Tx) error {
		if _, dead, err := tx.Get(ColTombstones, key); err != nil {
			return err
		} else if dead {
			return nil
		}
		return tx.Set(ColTombstones, key, Doc{"tenant": tenant, "case": caseID, "case_key": key})
	})
	if err != nil {
		return err
	}
	for _, col := range []string{ColContexts, ColLeases} {
		for {
			items, err := s.kv.Find(ctx, col, "case_key", key, batch)
			if err != nil {
				return fmt.Errorf("txstore: physical cleanup of a deleted case is pending: %w", err)
			}
			if len(items) == 0 {
				break
			}
			ids := make([]string, len(items))
			for i, it := range items {
				ids[i] = it.ID
			}
			if err := s.kv.DeleteMany(ctx, col, ids); err != nil {
				return fmt.Errorf("txstore: physical cleanup of a deleted case is pending: %w", err)
			}
		}
	}
	return nil
}

// Ping proves the store accepts a transactional write and a delete. It writes
// and removes one value-free probe document; it never writes a tombstone.
func (s *Store) Ping(ctx context.Context, probeID string) error {
	if err := s.kv.RunTx(ctx, func(tx Tx) error {
		return tx.Set(ColProbe, probeID, Doc{"probe": true})
	}); err != nil {
		return err
	}
	return s.kv.DeleteMany(ctx, ColProbe, []string{probeID})
}
