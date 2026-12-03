// Package workflow binds the compiler to authoritative case/source state.
package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

const heads = "privacy_source_heads_v1"
const roots = "privacy_case_roots_v1"
const policies = "privacy_active_policy_v1"
const pendingLifetime = 30 * time.Minute

type accessKey struct{}
type access struct {
	authority *Authority
	principal confidential.Principal
	check     func(context.Context, store.PrivacyHeader, confidential.Purpose) error
}

// Authority stores only value-free source metadata. An access grant is minted
// by verified HTTP middleware, never decoded from headers or a model argument.
type Authority struct {
	kv      txstore.KV
	headers store.PrivacyHeaders
	policy  confidential.Policy
	now     func() time.Time
	cleanup func(context.Context, string, string) error
}

func NewAuthority(kv txstore.KV, cases store.Cases, policy confidential.Policy, now func() time.Time) (*Authority, error) {
	h, ok := cases.(store.PrivacyHeaders)
	if kv == nil || !ok || now == nil || policy.Recipient == "" {
		return nil, confidential.ErrInvalidScope
	}
	return &Authority{kv: txstore.Memoized(kv), headers: memoHeaders{h}, policy: policy, now: now}, nil
}
func id(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
func number(d txstore.Doc, key string) (int64, bool) { v, ok := d[key].(int64); return v, ok }
func (a *Authority) policyDoc() txstore.Doc {
	return txstore.Doc{"id": a.policy.ID, "version": int64(a.policy.Version), "recipient": a.policy.Recipient}
}

// Activate accepts the same policy or a strictly newer explicitly configured
// version. Old instances cannot roll the shared policy backwards on restart.
func (a *Authority) Activate(ctx context.Context) error {
	return a.kv.RunTx(ctx, func(tx txstore.Tx) error {
		d, ok, err := tx.Get(policies, "active")
		if err != nil {
			return err
		}
		if ok {
			v, valid := number(d, "version")
			if !valid {
				return confidential.ErrUntrustedPolicy
			}
			if v > int64(a.policy.Version) {
				return confidential.ErrUntrustedPolicy
			}
			if v == int64(a.policy.Version) {
				if d["id"] != a.policy.ID || d["recipient"] != a.policy.Recipient {
					return confidential.ErrUntrustedPolicy
				}
				return nil
			}
		}
		return tx.Set(policies, "active", a.policyDoc())
	})
}
func (a *Authority) Current(ctx context.Context) error {
	d, ok, err := a.get(ctx, policies, "active")
	if err != nil {
		return err
	}
	v, valid := number(d, "version")
	if !ok || !valid || v != int64(a.policy.Version) || d["id"] != a.policy.ID || d["recipient"] != a.policy.Recipient {
		return confidential.ErrUntrustedPolicy
	}
	return nil
}
func (a *Authority) WithAccess(ctx context.Context, p confidential.Principal, check func(context.Context, store.PrivacyHeader, confidential.Purpose) error) context.Context {
	return context.WithValue(ctx, accessKey{}, access{a, p, check})
}
func (a *Authority) grant(ctx context.Context, p confidential.Principal) (access, error) {
	g, ok := ctx.Value(accessKey{}).(access)
	if !ok || g.authority != a || g.principal != p || p.Subject == "" || p.Tenant == "" || g.check == nil {
		return access{}, confidential.ErrDenied
	}
	return g, nil
}
func (a *Authority) Begin(ctx context.Context, p confidential.Principal, caseID, inputDigest string, pending bool) (confidential.Scope, error) {
	return a.BeginSource(ctx, p, caseID, "case", inputDigest, pending)
}

// BeginSource gives independently changing sources separate namespaces while
// binding all of them to the authoritative case input revision.
func (a *Authority) BeginSource(ctx context.Context, p confidential.Principal, caseID, source, inputDigest string, pending bool, expected ...uint64) (confidential.Scope, error) {
	probe := confidential.Scope{Tenant: p.Tenant, Case: caseID, Source: source, SourceVersion: 1, Policy: confidential.PolicyRef{ID: a.policy.ID, Version: a.policy.Version}}
	if err := probe.Validate(); err != nil {
		return confidential.Scope{}, err
	}
	g, err := a.grant(ctx, p)
	if err != nil {
		return confidential.Scope{}, err
	}
	if err = a.Current(ctx); err != nil {
		return confidential.Scope{}, err
	}
	h, err := a.headers.PrivacyHeader(ctx, caseID)
	if errors.Is(err, store.ErrNotFound) && pending {
		h = store.PrivacyHeader{ID: caseID, Pending: true}
		err = nil
	}
	if err != nil {
		return confidential.Scope{}, err
	}
	if len(expected) > 1 || (len(expected) == 1 && h.SourceVersion != expected[0]) {
		return confidential.Scope{}, confidential.ErrStale
	}
	if err = g.check(ctx, h, confidential.PurposeCustomerWorkflow); err != nil {
		return confidential.Scope{}, err
	}
	var v int64
	err = a.kv.RunTx(ctx, func(tx txstore.Tx) error {
		root, hasRoot, e := tx.Get(roots, id(caseID))
		if e != nil {
			return e
		}
		if hasRoot {
			if root["deleted"] == true {
				return confidential.ErrStale
			}
			if root["tenant"] != p.Tenant {
				return confidential.ErrDenied
			}
		}
		d, ok, e := tx.Get(heads, id(caseID, source))
		if e != nil {
			return e
		}
		v = 1
		if ok {
			if d["deleted"] == true {
				return confidential.ErrStale
			}
			if d["tenant"] != p.Tenant {
				return confidential.ErrDenied
			}
			old, valid := number(d, "version")
			if !valid || old < 1 {
				return confidential.ErrStale
			}
			v = old
			base, valid := number(d, "base")
			if !valid {
				return confidential.ErrStale
			}
			if d["input"] == inputDigest && uint64(base) == h.SourceVersion {
				return nil
			}
			v++
		}
		expires := int64(9223372036854775807)
		if h.Pending {
			expires = a.now().Add(pendingLifetime).UnixNano()
		}
		if !hasRoot {
			if e := tx.Set(roots, id(caseID), txstore.Doc{"case": caseID, "tenant": p.Tenant, "deleted": false}); e != nil {
				return e
			}
		}
		return tx.Set(heads, id(caseID, source), txstore.Doc{"case": caseID, "source": source, "tenant": p.Tenant, "subject": p.Subject, "version": v, "base": int64(h.SourceVersion), "input": inputDigest, "pending": h.Pending, "expires": expires, "gc_after_ns": expires, "deleted": false})
	})
	sc := confidential.Scope{Tenant: p.Tenant, Case: caseID, Source: source, SourceVersion: uint64(v), Policy: confidential.PolicyRef{ID: a.policy.ID, Version: a.policy.Version}}
	if err == nil {
		err = sc.Validate()
	}
	return sc, err
}
func (a *Authority) AuthorizeLeaseRelease(ctx context.Context, p confidential.Principal, s confidential.Scope, purpose confidential.Purpose) error {
	return a.authorize(ctx, p, s, purpose, true)
}
func (a *Authority) Authorize(ctx context.Context, p confidential.Principal, s confidential.Scope, purpose confidential.Purpose) error {
	return a.authorize(ctx, p, s, purpose, false)
}
func (a *Authority) authorize(ctx context.Context, p confidential.Principal, s confidential.Scope, purpose confidential.Purpose, release bool) error {
	g, err := a.grant(ctx, p)
	if err != nil {
		return err
	}
	if p.Tenant != s.Tenant {
		return confidential.ErrDenied
	}
	// The root, head and case header are independent reads; fetch them at
	// once and check them in the same order as before.
	type docRead struct {
		d   txstore.Doc
		ok  bool
		err error
	}
	type headerRead struct {
		h   store.PrivacyHeader
		err error
	}
	headC, headerC := make(chan docRead, 1), make(chan headerRead, 1)
	go func() {
		d, ok, err := a.kv.Get(ctx, heads, id(s.Case, s.Source))
		headC <- docRead{d, ok, err}
	}()
	go func() {
		h, err := a.headers.PrivacyHeader(ctx, s.Case)
		headerC <- headerRead{h, err}
	}()
	root, exists, err := a.kv.Get(ctx, roots, id(s.Case))
	if err != nil {
		return err
	}
	if !exists || root["deleted"] == true {
		return confidential.ErrStale
	}
	if root["tenant"] != p.Tenant {
		return confidential.ErrDenied
	}
	if !release {
		if err = a.checkImport(ctx, p, root); err != nil {
			return err
		}
	}
	if purpose == confidential.PurposeMaintenance && s.Source == "maintenance" {
		hr := <-headerC
		if hr.err != nil {
			return hr.err
		}
		return g.checkMemo(ctx, hr.h, purpose)
	}
	hd := <-headC
	d, ok, err := hd.d, hd.ok, hd.err
	if err != nil {
		return err
	}
	if !ok || d["deleted"] == true {
		return confidential.ErrStale
	}
	if d["tenant"] != p.Tenant {
		return confidential.ErrDenied
	}
	hr := <-headerC
	h, err := hr.h, hr.err
	if errors.Is(err, store.ErrNotFound) && d["pending"] == true {
		exp, valid := number(d, "expires")
		workspace, _ := d["workspace"].(string)
		if !valid || a.now().UnixNano() >= exp || (d["subject"] != p.Subject && workspace == "") {
			return confidential.ErrStale
		}
		h = store.PrivacyHeader{ID: s.Case, Pending: true, Workspace: workspace}
		err = nil
	}
	if err != nil {
		return err
	}
	if err = g.checkMemo(ctx, h, purpose); err != nil {
		return err
	}
	if !release && !h.Pending && root["import_source"] != nil && root["import_finalized"] != true {
		return confidential.ErrStale
	}
	if purpose == confidential.PurposeMaintenance && s.Source == "maintenance" {
		return nil
	}
	v, valid := number(d, "version")
	if !valid || s.SourceVersion == 0 || s.SourceVersion > uint64(v) {
		return confidential.ErrDenied
	}
	if purpose == confidential.PurposeHuman || purpose == confidential.PurposeMaintenance || release {
		return nil
	}
	if err = a.Current(ctx); err != nil {
		return err
	}
	if s.Policy.ID != a.policy.ID || s.Policy.Version != a.policy.Version || s.SourceVersion != uint64(v) {
		return confidential.ErrStale
	}
	base, valid := number(d, "base")
	if !valid || uint64(base) != h.SourceVersion {
		return confidential.ErrStale
	}
	return nil
}

// Tombstone is called only by the case store's authorized delete/retention
// path, before cache cleanup and physical deletion. It is idempotent.
func (a *Authority) Tombstone(ctx context.Context, caseID string) error {
	return a.kv.RunTx(ctx, func(tx txstore.Tx) error {
		d, ok, err := tx.Get(roots, id(caseID))
		if err != nil {
			return err
		}
		if !ok {
			d = txstore.Doc{"case": caseID}
		}
		d["deleted"] = true
		return tx.Set(roots, id(caseID), d)
	})
}

// Tenant reads value-free metadata for the trusted physical deletion hook.
func (a *Authority) Tenant(ctx context.Context, caseID string) (string, error) {
	d, ok, err := a.kv.Get(ctx, roots, id(caseID))
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
	t, _ := d["tenant"].(string)
	return t, nil
}

type memoHeaders struct{ store.PrivacyHeaders }

func (m memoHeaders) PrivacyHeader(ctx context.Context, id string) (store.PrivacyHeader, error) {
	return MemoHeader(ctx, m.PrivacyHeaders, id)
}

// MemoHeader reads a case's privacy header once per read memo.
func MemoHeader(ctx context.Context, h store.PrivacyHeaders, id string) (store.PrivacyHeader, error) {
	return txstore.Remember(ctx, "privacy_header\x00"+id, func() (store.PrivacyHeader, error) { return h.PrivacyHeader(ctx, id) })
}
