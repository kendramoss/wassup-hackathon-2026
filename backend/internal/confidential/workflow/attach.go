package workflow

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
)

// Attach promotes the pending source to the case with the SAME server-minted
// identity after its authorized creation. It cannot attach an arbitrary case
// or revive a tombstone. File-reference attachment is a separate Task 6 API.
func (a *Authority) Attach(ctx context.Context, p confidential.Principal, s confidential.Scope) error {
	g, err := a.grant(ctx, p)
	if err != nil {
		return err
	}
	if err = a.Current(ctx); err != nil {
		return err
	}
	h, err := a.headers.PrivacyHeader(ctx, s.Case)
	if err != nil {
		return err
	}
	if err = g.check(ctx, h, confidential.PurposeCustomerWorkflow); err != nil {
		return err
	}
	return a.kv.RunTx(ctx, func(tx txstore.Tx) error {
		root, ok, e := tx.Get(roots, id(s.Case))
		if e != nil {
			return e
		}
		if !ok || root["deleted"] == true {
			return confidential.ErrStale
		}
		if root["tenant"] != p.Tenant || s.Tenant != p.Tenant {
			return confidential.ErrDenied
		}
		d, ok, e := tx.Get(heads, id(s.Case, s.Source))
		if e != nil {
			return e
		}
		if !ok {
			return confidential.ErrStale
		}
		v, valid := number(d, "version")
		if !valid || v != int64(s.SourceVersion) || d["subject"] != p.Subject {
			return confidential.ErrStale
		}
		if d["pending"] != true {
			return nil
		}
		if e = a.checkImportTx(tx, root); e != nil {
			return e
		}
		exp, valid := number(d, "expires")
		if !valid || a.now().UnixNano() >= exp {
			return confidential.ErrStale
		}
		d["pending"] = false
		d["base"] = int64(h.SourceVersion)
		d["expires"] = int64(9223372036854775807)
		d["gc_after_ns"] = int64(9223372036854775807)
		return tx.Set(heads, id(s.Case, s.Source), d)
	})
}
