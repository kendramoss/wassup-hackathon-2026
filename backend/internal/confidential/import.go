package confidential

import "context"

type PreparedImportAuthorizer interface {
	AuthorizePreparedImport(context.Context, Principal, Scope, Scope) error
}

// ImportSourceProjection is distinct from same-case history rebasing. Only an
// authorizer-backed atomic import claim permits reading this exact source map.
// Originals remain inside the compiler and the target gets its own tokens.
func (s *Service) ImportSourceProjection(ctx context.Context, p Principal, source, target Scope, to *Projector) error {
	if to == nil || to.scope != target {
		return ErrDenied
	}
	a, ok := s.cfg.Authorizer.(PreparedImportAuthorizer)
	if !ok {
		return ErrDenied
	}
	if err := a.AuthorizePreparedImport(ctx, p, source, target); err != nil {
		return err
	}
	rec, err := s.cfg.Store.GetContext(ctx, source)
	if err != nil {
		return mapStore(err)
	}
	es, err := s.open(rec)
	if err != nil {
		return err
	}
	if to.rebase == nil {
		to.rebase = map[string]string{}
	}
	for _, e := range es {
		token, err := to.vocab.Token(e.Class, e.Value)
		if err != nil {
			return err
		}
		to.rebase[e.Token] = token
	}
	return nil
}
