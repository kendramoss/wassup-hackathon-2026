package enforce_test

import (
	"context"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
)

func TestSemanticQueryRechecksExpiredDeletedRevokedAndSourceContexts(t *testing.T) {
	for _, kind := range []string{"expired", "deleted", "revoked", "source"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t)
			ctx, _ := f.bind(t, "tenant", "semantic")
			idx := semanticIndex()
			if _, err := idx.Search(ctx, "steel", 1, func(domain.Ruling) bool { return true }); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "expired":
				f.clock.Advance(31 * time.Minute)
			case "deleted":
				if err := f.rt.Service().DeleteCase(context.Background(), alice("tenant"), "tenant", "semantic"); err != nil {
					t.Fatal(err)
				}
			case "revoked":
				f.auth.Revoke("tenant", "alice", "semantic")
			case "source":
				f.auth.RegisterSource("tenant", "semantic", "different-source", 1)
			}
			if _, err := idx.Search(ctx, "steel", 1, func(domain.Ruling) bool { return true }); err == nil {
				t.Fatal("stale query authority accepted")
			}
		})
	}
}

func TestSemanticQueryRecencyUsesTheSamePrivateProjection(t *testing.T) {
	f := newFixture(t)
	ctx, op := f.bind(t, "tenant", "semantic")
	token := semanticToken(t, f, ctx, op)
	got, err := (&retrieval.Recency{BM25: semanticIndex()}).Search(ctx, "steel "+token, 1, func(domain.Ruling) bool { return true })
	if err != nil || len(got) != 1 || got[0].Ruling.ID != "manufacturing" {
		t.Fatalf("recency query: %+v / %v", got, err)
	}
}
