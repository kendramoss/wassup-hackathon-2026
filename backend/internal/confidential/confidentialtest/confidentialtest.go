// Package confidentialtest holds test utilities for package confidential: an
// in-memory Store, a controllable Clock, an explicit-grant Authorizer and a
// Store conformance suite. It is never imported by production code.
package confidentialtest

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// Clock is a manually advanced clock.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

// NewClock starts at a fixed instant.
func NewClock() *Clock { return &Clock{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)} }

// Now returns the current fake time.
func (c *Clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

// Advance moves the clock forward.
func (c *Clock) Advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

// Authorizer allows only explicitly granted (tenant, subject, case, purpose).
type Authorizer struct {
	mu      sync.Mutex
	grants  map[string]bool
	sources map[[2]string]map[string]uint64 // (tenant, case) -> source -> highest minted version
}

// NewAuthorizer returns an authorizer that denies everything.
func NewAuthorizer() *Authorizer {
	return &Authorizer{grants: map[string]bool{}, sources: map[[2]string]map[string]uint64{}}
}

func gkey(tenant, subject, caseID string, p confidential.Purpose) string {
	return strings.Join([]string{tenant, subject, caseID, string(p)}, "\x00")
}

// Grant allows subject to use caseID in tenant for the purposes.
func (a *Authorizer) Grant(tenant, subject, caseID string, purposes ...confidential.Purpose) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range purposes {
		a.grants[gkey(tenant, subject, caseID, p)] = true
	}
}

// Revoke withdraws every grant of subject on caseID in tenant, as an access
// change that happens while an operation is already running.
func (a *Authorizer) Revoke(tenant, subject, caseID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k := range a.grants {
		if strings.HasPrefix(k, strings.Join([]string{tenant, subject, caseID}, "\x00")+"\x00") {
			delete(a.grants, k)
		}
	}
}

// RegisterSource records that source belongs to the case and that versions up
// to maxVersion were minted. Once a case has any registered source, scopes for
// other sources or later versions are denied, as a real adapter must do.
func (a *Authorizer) RegisterSource(tenant, caseID, source string, maxVersion uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	k := [2]string{tenant, caseID}
	if a.sources[k] == nil {
		a.sources[k] = map[string]uint64{}
	}
	a.sources[k][source] = maxVersion
}

// Authorize implements confidential.Authorizer.
func (a *Authorizer) Authorize(_ context.Context, p confidential.Principal, s confidential.Scope, purpose confidential.Purpose) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p.Tenant == s.Tenant && a.grants[gkey(p.Tenant, p.Subject, s.Case, purpose)] {
		if reg, ok := a.sources[[2]string{s.Tenant, s.Case}]; ok {
			if max, known := reg[s.Source]; !known || s.SourceVersion > max {
				return confidential.ErrDenied
			}
		}
		return nil
	}
	return confidential.ErrDenied
}

// MemStore is an in-memory confidential.Store with the documented atomic
// semantics, plus inspection helpers for tests.
type MemStore struct {
	mu       sync.Mutex
	recs     map[confidential.Scope]confidential.Record
	leases   map[string]confidential.Lease
	deleted  map[[2]string]bool
	failNext error
}

// NewMemStore returns an empty store.
func NewMemStore() *MemStore {
	return &MemStore{recs: map[confidential.Scope]confidential.Record{}, leases: map[string]confidential.Lease{}, deleted: map[[2]string]bool{}}
}

// FailNext makes the next store call fail with err (for outage tests).
func (m *MemStore) FailNext(err error) { m.mu.Lock(); m.failNext = err; m.mu.Unlock() }

func (m *MemStore) fail() error {
	if m.failNext != nil {
		e := m.failNext
		m.failNext = nil
		return e
	}
	return nil
}

func (m *MemStore) GetContext(_ context.Context, s confidential.Scope) (confidential.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail(); err != nil {
		return confidential.Record{}, err
	}
	if m.deleted[[2]string{s.Tenant, s.Case}] {
		return confidential.Record{}, confidential.ErrDeleted
	}
	r, ok := m.recs[s]
	if !ok {
		return confidential.Record{}, confidential.ErrNotFound
	}
	return r, nil
}

func (m *MemStore) PutContext(_ context.Context, rec confidential.Record, expect uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail(); err != nil {
		return err
	}
	if m.deleted[[2]string{rec.Scope.Tenant, rec.Scope.Case}] {
		return confidential.ErrDeleted
	}
	cur := m.recs[rec.Scope]
	if cur.Revision != expect || rec.Revision != expect+1 {
		return confidential.ErrConflict
	}
	m.recs[rec.Scope] = rec
	return nil
}

func (m *MemStore) ListCase(_ context.Context, tenant, caseID string) ([]confidential.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail(); err != nil {
		return nil, err
	}
	if m.deleted[[2]string{tenant, caseID}] {
		return nil, confidential.ErrDeleted
	}
	var out []confidential.Record
	for s, r := range m.recs {
		if s.Tenant == tenant && s.Case == caseID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Scope.SourceVersion < out[j].Scope.SourceVersion })
	return out, nil
}

func (m *MemStore) DeleteCase(_ context.Context, tenant, caseID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail(); err != nil {
		return err
	}
	m.deleted[[2]string{tenant, caseID}] = true
	for s := range m.recs {
		if s.Tenant == tenant && s.Case == caseID {
			delete(m.recs, s)
		}
	}
	for id, l := range m.leases {
		if l.Scope.Tenant == tenant && l.Scope.Case == caseID {
			delete(m.leases, id)
		}
	}
	return nil
}

func (m *MemStore) AcquireLease(_ context.Context, l confidential.Lease) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail(); err != nil {
		return err
	}
	if m.deleted[[2]string{l.Scope.Tenant, l.Scope.Case}] {
		return confidential.ErrDeleted
	}
	if _, ok := m.recs[l.Scope]; !ok {
		return confidential.ErrNotFound
	}
	m.leases[l.ID] = l
	return nil
}

func (m *MemStore) GetLease(_ context.Context, id string) (confidential.Lease, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail(); err != nil {
		return confidential.Lease{}, err
	}
	l, ok := m.leases[id]
	if !ok {
		return confidential.Lease{}, confidential.ErrNotFound
	}
	return l, nil
}

func (m *MemStore) DeleteLease(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.leases, id)
	return nil
}

func (m *MemStore) DeleteExpiredLeases(_ context.Context, before time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, l := range m.leases {
		if !l.Expires.After(before) {
			delete(m.leases, id)
			n++
		}
	}
	return n, nil
}

// Leases is the number of stored leases.
func (m *MemStore) Leases() int { m.mu.Lock(); defer m.mu.Unlock(); return len(m.leases) }

// Dump renders everything the store holds, for plaintext-leak assertions.
func (m *MemStore) Dump() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var b strings.Builder
	for _, r := range m.recs {
		fmt.Fprintf(&b, "%+v\n", r)
	}
	for _, l := range m.leases {
		fmt.Fprintf(&b, "%+v\n", l)
	}
	return b.String()
}

var _ confidential.Store = (*MemStore)(nil)
