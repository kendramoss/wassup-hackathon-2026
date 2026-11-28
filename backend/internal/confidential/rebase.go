package confidential

import "context"

// RebaseCase imports only token-to-token translations from authorized earlier
// contexts of this same case. Raw entries are decrypted inside the compiler;
// neither their originals nor a reverse-map capability leave this package.
// The caller must already be authorized for the current target scope, and
// maintenance access must permit reading related retained context versions.
func (s *Service) RebaseCase(ctx context.Context, p Principal, target Scope, to *Projector) error {
	if to == nil || to.scope != target {
		return ErrDenied
	}
	if _, err := s.check(ctx, p, target, PurposeCustomerWorkflow); err != nil {
		return err
	}
	records, err := s.cfg.Store.ListCase(ctx, target.Tenant, target.Case)
	if err != nil {
		return mapStore(err)
	}
	to.rebase = map[string]string{}
	for _, r := range records {
		if r.Scope == target {
			continue
		}
		if r.Scope.Tenant != target.Tenant || r.Scope.Case != target.Case {
			return ErrDenied
		}
		if err = s.authorize(ctx, p, r.Scope, PurposeMaintenance); err != nil {
			return err
		}
		entries, e := s.open(r)
		if e != nil {
			return e
		}
		for _, old := range entries {
			tok, e := to.vocab.Token(old.Class, old.Value)
			if e != nil {
				return e
			}
			to.rebase[old.Token] = tok
		}
	}
	return nil
}
