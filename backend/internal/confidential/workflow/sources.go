package workflow

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

const uploads = "privacy_uploads_v1"

type UploadRef struct {
	ID      string             `json:"source_id"`
	Scope   confidential.Scope `json:"-"`
	Expires time.Time          `json:"expires_at"`
}

func (a *Authority) SaveUpload(ctx context.Context, p confidential.Principal, s confidential.Scope, body confidential.Artifact, workspace string) (UploadRef, error) {
	if err := a.Authorize(ctx, p, s, confidential.PurposeCustomerWorkflow); err != nil {
		return UploadRef{}, err
	}
	g, err := a.grant(ctx, p)
	if err != nil {
		return UploadRef{}, err
	}
	if workspace != "" {
		if err = g.check(ctx, store.PrivacyHeader{ID: s.Case, Pending: true, Workspace: workspace}, confidential.PurposeCustomerWorkflow); err != nil {
			return UploadRef{}, err
		}
	}
	var b [20]byte
	if _, err = rand.Read(b[:]); err != nil {
		return UploadRef{}, err
	}
	ref := UploadRef{ID: "src_" + hex.EncodeToString(b[:]), Scope: s, Expires: a.now().Add(pendingLifetime)}
	encoded, _ := json.Marshal(s)
	err = a.kv.RunTx(ctx, func(tx txstore.Tx) error {
		root, ok, e := tx.Get(roots, id(s.Case))
		if e != nil {
			return e
		}
		if !ok || root["deleted"] == true || root["tenant"] != p.Tenant {
			return confidential.ErrDenied
		}
		head, ok, e := tx.Get(heads, id(s.Case, s.Source))
		if e != nil {
			return e
		}
		v, valid := number(head, "version")
		if !ok || !valid || v != int64(s.SourceVersion) || head["deleted"] == true {
			return confidential.ErrStale
		}
		if workspace != "" && head["pending"] == true {
			head["workspace"] = workspace
			if e = tx.Set(heads, id(s.Case, s.Source), head); e != nil {
				return e
			}
		}
		return tx.Set(uploads, id(ref.ID), txstore.Doc{"id": ref.ID, "case": s.Case, "tenant": p.Tenant, "scope": string(encoded), "expires": ref.Expires.UnixNano(), "key": body.KeyID, "sealed": body.Sealed})
	})
	return ref, err
}
func (a *Authority) ResolveUpload(ctx context.Context, p confidential.Principal, sourceID string) (UploadRef, confidential.Artifact, error) {
	if len(sourceID) != 44 || sourceID[:4] != "src_" {
		return UploadRef{}, confidential.Artifact{}, confidential.ErrDenied
	}
	d, ok, err := a.kv.Get(ctx, uploads, id(sourceID))
	if err != nil {
		return UploadRef{}, confidential.Artifact{}, err
	}
	exp, valid := number(d, "expires")
	if !ok || !valid || d["id"] != sourceID || a.now().UnixNano() >= exp {
		return UploadRef{}, confidential.Artifact{}, confidential.ErrDenied
	}
	var s confidential.Scope
	raw, _ := d["scope"].(string)
	if json.Unmarshal([]byte(raw), &s) != nil || s.Validate() != nil || s.Tenant != d["tenant"] {
		return UploadRef{}, confidential.Artifact{}, confidential.ErrDenied
	}
	if s.Tenant != p.Tenant {
		g, e := a.grant(ctx, p)
		if e != nil {
			return UploadRef{}, confidential.Artifact{}, e
		}
		h, e := a.headers.PrivacyHeader(ctx, s.Case)
		if e != nil || !h.Pinned {
			return UploadRef{}, confidential.Artifact{}, confidential.ErrDenied
		}
		p.Tenant = s.Tenant
		ctx = a.WithAccess(ctx, p, g.check)
	}
	if err = a.Authorize(ctx, p, s, confidential.PurposeCustomerWorkflow); err != nil {
		return UploadRef{}, confidential.Artifact{}, err
	}
	key, _ := d["key"].(string)
	sealed, _ := d["sealed"].(string)
	if key == "" || sealed == "" {
		return UploadRef{}, confidential.Artifact{}, confidential.ErrStale
	}
	return UploadRef{sourceID, s, time.Unix(0, exp)}, confidential.Artifact{KeyID: key, Sealed: sealed}, nil
}
