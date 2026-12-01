package workflow

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

func (a *Authority) checkImportTx(tx txstore.Tx, root txstore.Doc) error {
	sourceID, _ := root["import_source"].(string)
	if sourceID == "" || root["import_finalized"] == true {
		return nil
	}
	u, ok, e := tx.Get(uploads, id(sourceID))
	if e != nil {
		return e
	}
	exp, valid := number(u, "expires")
	if !ok || !valid || a.now().UnixNano() >= exp || u["scope"] != root["import_scope"] {
		return confidential.ErrStale
	}
	var sc confidential.Scope
	raw, _ := u["scope"].(string)
	if json.Unmarshal([]byte(raw), &sc) != nil {
		return confidential.ErrStale
	}
	sr, ok, e := tx.Get(roots, id(sc.Case))
	if e != nil {
		return e
	}
	if !ok || sr["deleted"] == true {
		return confidential.ErrStale
	}
	h, ok, e := tx.Get(heads, id(sc.Case, sc.Source))
	if e != nil {
		return e
	}
	version, valid := number(h, "version")
	if !ok || !valid || version != int64(sc.SourceVersion) || h["deleted"] == true {
		return confidential.ErrStale
	}
	policy, ok, e := tx.Get(policies, "active")
	if e != nil {
		return e
	}
	v, valid := number(policy, "version")
	if !ok || !valid || v != int64(sc.Policy.Version) || policy["id"] != sc.Policy.ID || policy["recipient"] != a.policy.Recipient {
		return confidential.ErrStale
	}
	return nil
}
func (a *Authority) checkImport(ctx context.Context, p confidential.Principal, root txstore.Doc) error {
	sourceID, _ := root["import_source"].(string)
	if sourceID == "" || root["import_finalized"] == true {
		return nil
	}
	ref, _, e := a.ResolveUpload(ctx, p, sourceID)
	if e != nil {
		return e
	}
	encoded, _ := json.Marshal(ref.Scope)
	if root["import_scope"] != string(encoded) {
		return confidential.ErrStale
	}
	return nil
}

// ClaimImport connects one authorized immutable prepared source to a new,
// independently authorized target. Reusing a target is never an overwrite.
func (a *Authority) ClaimImport(ctx context.Context, p confidential.Principal, source UploadRef, target confidential.Scope) error {
	ref, _, err := a.ResolveUpload(ctx, p, source.ID)
	if err != nil {
		return err
	}
	if ref.Scope != source.Scope || source.Scope.Case == target.Case {
		return confidential.ErrDenied
	}
	if err = a.Authorize(ctx, p, target, confidential.PurposeCustomerWorkflow); err != nil {
		return err
	}
	if _, err = a.headers.PrivacyHeader(ctx, target.Case); !errors.Is(err, store.ErrNotFound) {
		if err != nil {
			return err
		}
		return confidential.ErrConflict
	}
	encoded, _ := json.Marshal(source.Scope)
	return a.kv.RunTx(ctx, func(tx txstore.Tx) error {
		root, ok, e := tx.Get(roots, id(target.Case))
		if e != nil {
			return e
		}
		if !ok || root["deleted"] == true || root["tenant"] != p.Tenant || root["import_source"] != nil {
			return confidential.ErrDenied
		}
		h, ok, e := tx.Get(heads, id(target.Case, target.Source))
		if e != nil {
			return e
		}
		v, valid := number(h, "version")
		if !ok || !valid || v != int64(target.SourceVersion) || h["pending"] != true || h["subject"] != p.Subject {
			return confidential.ErrDenied
		}
		root["import_source"] = source.ID
		root["import_scope"] = string(encoded)
		root["import_finalized"] = false
		if e = a.checkImportTx(tx, root); e != nil {
			return e
		}
		return tx.Set(roots, id(target.Case), root)
	})
}
func (a *Authority) ValidateImportPublication(ctx context.Context, p confidential.Principal, target confidential.Scope) error {
	root, ok, e := a.kv.Get(ctx, roots, id(target.Case))
	if e != nil {
		return e
	}
	if !ok || root["deleted"] == true {
		return confidential.ErrStale
	}
	sourceID, _ := root["import_source"].(string)
	if sourceID == "" {
		return nil
	}
	if _, _, e = a.ResolveUpload(ctx, p, sourceID); e != nil {
		return e
	}
	g, e := a.grant(ctx, p)
	if e != nil {
		return e
	}
	h, e := a.headers.PrivacyHeader(ctx, target.Case)
	if e != nil {
		return e
	}
	if e = g.check(ctx, h, confidential.PurposeCustomerWorkflow); e != nil {
		return e
	}
	return a.kv.RunTx(ctx, func(tx txstore.Tx) error {
		current, ok, e := tx.Get(roots, id(target.Case))
		if e != nil {
			return e
		}
		if !ok || current["deleted"] == true || current["tenant"] != p.Tenant || current["import_scope"] != root["import_scope"] || current["import_finalized"] == true {
			return confidential.ErrStale
		}
		if e = a.checkImportTx(tx, current); e != nil {
			return e
		}
		current["import_finalized"] = true
		return tx.Set(roots, id(target.Case), current)
	})
}
func (a *Authority) AuthorizePreparedImport(ctx context.Context, p confidential.Principal, source, target confidential.Scope) error {
	if err := a.Authorize(ctx, p, target, confidential.PurposeCustomerWorkflow); err != nil {
		return err
	}
	root, ok, err := a.kv.Get(ctx, roots, id(target.Case))
	if err != nil {
		return err
	}
	encoded, _ := json.Marshal(source)
	if !ok || root["import_scope"] != string(encoded) || root["import_finalized"] == true {
		return confidential.ErrDenied
	}
	return a.checkImport(ctx, p, root)
}
func CompileImportedValue(ctx context.Context, rt *enforce.Runtime, p confidential.Principal, source, target confidential.Scope, groups []string, input any, purposes ...confidential.Purpose) (confidential.Compiled, any, error) {
	purpose := confidential.PurposeCustomerWorkflow
	if len(purposes) == 1 {
		purpose = purposes[0]
	} else if len(purposes) > 1 {
		return confidential.Compiled{}, nil, confidential.ErrDenied
	}
	var out any
	c, e := rt.Service().Compile(ctx, p, target, purpose, func(pr *confidential.Projector) error {
		pr.AllowFunctionalIDs(groups...)
		if TextTaintFrom(ctx) {
			pr.TaintTables()
		}
		if e := rt.Service().RebaseCase(ctx, p, target, pr); e != nil {
			return e
		}
		if e := rt.Service().ImportSourceProjection(ctx, p, source, target, pr); e != nil {
			return e
		}
		for pass := 0; pass < 4; pass++ {
			before := pr.Known()
			pr.SeedKnown()
			var e error
			out, e = projectValue(pr, "", input)
			if e != nil {
				return e
			}
			if pr.Known() == before {
				return nil
			}
		}
		return confidential.ErrAmbiguousEntity
	})
	return c, out, e
}
