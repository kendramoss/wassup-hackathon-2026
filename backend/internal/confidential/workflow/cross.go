package workflow

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/cross"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"time"
)

// PublicCROSS is the outer boundary for every public CROSS consumer, including
// tariff suggestion paths that do not use verifier.Searcher.
type PublicCROSS struct{ Inner cross.Client }

func (c PublicCROSS) Search(ctx context.Context, _ string, before time.Time, limit int) ([]cross.SearchHit, error) {
	q, _ := ctx.Value(publicProductKey{}).(string)
	if q == "" || c.Inner == nil {
		return nil, confidential.ErrDenied
	}
	return c.Inner.Search(ctx, q, before, limit)
}
func (c PublicCROSS) Ruling(ctx context.Context, id string) (cross.Ruling, error) {
	if !domain.ValidRulingID(id) || c.Inner == nil {
		return cross.Ruling{}, confidential.ErrDenied
	}
	return c.Inner.Ruling(ctx, id)
}
