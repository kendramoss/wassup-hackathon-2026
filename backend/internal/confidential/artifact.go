package confidential

import (
	"context"
	"strings"
)

type Artifact struct {
	KeyID  string `json:"key_id"`
	Sealed string `json:"sealed"`
}

func artifactAAD(sc Scope, label, key string) string {
	return "prepared-artifact.v1\x00" + ctxString(sc, 0, key) + "\x00" + label
}

func (s *Service) SealArtifact(ctx context.Context, p Principal, sc Scope, purpose Purpose, label, plain string) (Artifact, error) {
	if label == "" || len(label) > 128 || len(plain) > 1<<20 {
		return Artifact{}, ErrInputTooLarge
	}
	if _, err := s.check(ctx, p, sc, purpose); err != nil {
		return Artifact{}, err
	}
	key := s.cfg.Keys.Current
	sealed, err := s.sealers[key].Seal(plain, artifactAAD(sc, label, key))
	if err != nil {
		return Artifact{}, ErrInvalidKey
	}
	return Artifact{key, sealed}, nil
}
func (s *Service) OpenArtifact(ctx context.Context, p Principal, sc Scope, purpose Purpose, label string, a Artifact) (string, error) {
	if _, err := s.check(ctx, p, sc, purpose); err != nil {
		return "", err
	}
	sl, ok := s.sealers[a.KeyID]
	if !ok {
		return "", ErrInvalidKey
	}
	plain, err := sl.Open(a.Sealed, artifactAAD(sc, label, a.KeyID))
	if err != nil {
		return "", ErrInvalidKey
	}
	return plain, nil
}

// RestoreValue only renders a detached authorized human result. It never mutates
// the model/workflow snapshot and never looks beyond this one case.
func (s *Service) RestoreValue(ctx context.Context, p Principal, caseID string, purpose Purpose, v any) (any, error) {
	if purpose != PurposeHuman {
		return nil, ErrRestorationDenied
	}
	records, err := s.cfg.Store.ListCase(ctx, p.Tenant, caseID)
	if err != nil {
		return nil, mapStore(err)
	}
	var entries []entry
	seen := map[string]string{}
	for _, rec := range records {
		if _, err = s.restoreView(ctx, p, rec.Scope, purpose); err != nil {
			return nil, err
		}
		es, e := s.open(rec)
		if e != nil {
			return nil, e
		}
		for _, en := range es {
			if prev, ok := seen[en.Token]; ok && prev != en.Value {
				return nil, ErrUnknownToken
			}
			if _, ok := seen[en.Token]; !ok {
				entries = append(entries, en)
				seen[en.Token] = en.Value
			}
		}
	}
	view := newView(entries)
	var walk func(any) (any, error)
	walk = func(x any) (any, error) {
		switch x := x.(type) {
		case string:
			return restoreString(view, x)
		case []any:
			out := make([]any, len(x))
			for i, y := range x {
				z, e := walk(y)
				if e != nil {
					return nil, e
				}
				out[i] = z
			}
			return out, nil
		case map[string]any:
			out := make(map[string]any, len(x))
			for k, y := range x {
				nk := k
				if strings.Contains(k, "[") {
					nk, err = restoreString(view, k)
					if err != nil {
						return nil, err
					}
				}
				if _, exists := out[nk]; exists {
					return nil, ErrAmbiguousEntity
				}
				z, e := walk(y)
				if e != nil {
					return nil, e
				}
				out[nk] = z
			}
			return out, nil
		case nil, bool, float64:
			return x, nil
		default:
			return nil, ErrAmbiguousEntity
		}
	}
	return walk(v)
}
