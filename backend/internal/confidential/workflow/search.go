package workflow

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/verifier"
)

type publicProductKey struct{}

var publicHTS = regexp.MustCompile(`^[0-9]{4}(?:[.]?[0-9]{2}){0,3}$`)

// WithPublicProduct conveys only closed, validated public fields. It grants no
// authority and includes no product name, party, plant id or arbitrary prose.
func WithPublicProduct(ctx context.Context, p *domain.Product) context.Context {
	set := map[string]bool{}
	if p != nil {
		if publicHTS.MatchString(p.HTS) {
			set[p.HTS] = true
		}
		for _, pl := range p.Plants {
			n := domain.NormalizeCountry(pl.Country)
			if _, ok := domain.KnownCountry(n); ok {
				set[n] = true
			}
		}
		for _, c := range p.Components {
			n := domain.NormalizeCountry(c.MadeIn)
			if _, ok := domain.KnownCountry(n); ok {
				set[n] = true
			}
		}
	}
	terms := make([]string, 0, len(set))
	for term := range set {
		terms = append(terms, term)
	}
	sort.Strings(terms)
	if len(terms) > 12 {
		terms = terms[:12]
	}
	return context.WithValue(ctx, publicProductKey{}, strings.Join(terms, " "))
}

// PublicSearcher never forwards the model's query to a public service. It uses
// validated code/country fields there and retains full-text local retrieval.
// Without safe public fields the query stays entirely on the local index.
type PublicSearcher struct{ Remote, Local verifier.Searcher }

func (s PublicSearcher) Search(ctx context.Context, query string, before time.Time, exclude map[string]bool) ([]verifier.Hit, error) {
	var out []verifier.Hit
	var remoteErr error
	if public, _ := ctx.Value(publicProductKey{}).(string); public != "" && s.Remote != nil {
		out, remoteErr = s.Remote.Search(ctx, public, before, exclude)
	}
	if s.Local == nil {
		return out, remoteErr
	}
	local, err := s.Local.Search(ctx, query, before, exclude)
	if err != nil && len(out) == 0 {
		return nil, err
	}
	seen := map[string]bool{}
	for _, h := range out {
		seen[h.ID] = true
	}
	for _, h := range local {
		if !seen[h.ID] {
			out = append(out, h)
			seen[h.ID] = true
		}
		if len(out) >= verifier.SearchHits {
			break
		}
	}
	if len(out) > verifier.SearchHits {
		out = out[:verifier.SearchHits]
	}
	return out, nil
}
func (s PublicSearcher) Read(ctx context.Context, id string, before time.Time, exclude map[string]bool) (string, error) {
	if domain.ValidRulingID(id) && s.Remote != nil {
		text, err := s.Remote.Read(ctx, id, before, exclude)
		if err == nil {
			return text, nil
		}
	}
	if s.Local != nil {
		return s.Local.Read(ctx, id, before, exclude)
	}
	return "", confidential.ErrDenied
}
