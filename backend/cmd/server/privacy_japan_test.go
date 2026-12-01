package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/config"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpengine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/spend"
)

func japanCase() domain.Case {
	return domain.Case{
		Date:    time.Date(2025, 10, 1, 14, 0, 0, 0, time.UTC),
		Japan:   &domain.JapanInput{Agreement: "RCEP", HS: "1704.90-010"},
		Facts:   "Sugar confectionery manufactured and packaged in Vietnam, imported into Japan under the RCEP.",
		Product: &domain.Product{Components: []domain.Component{{Name: "chocolate", MadeIn: "Other", HTS: "1806.20"}}},
	}
}

// The separately constructed Japan clients (a dedicated gateway and the fake
// provider's own raw client) carry their own guard, not the shared one.
func TestSeparatelyConstructedJapanClientsAreGuarded(t *testing.T) {
	meter := spend.New(spend.NewMemory(), 100)
	t.Run("dedicated gateway", func(t *testing.T) {
		t.Setenv("JAPAN_LITELLM_BASE_URL", "https://127.0.0.1:1/v1") // never dialled: the guard refuses first
		t.Setenv("JAPAN_LITELLM_API_KEY", "unit-test-key")
		tp := newTestPrivacy(t)
		got, err := japanAuthority(config.Config{LLMProvider: config.ProviderVertex, JapanEngine: true, LLMTimeout: 2 * time.Second}, nil, meter, tp.rt, quiet())
		if err != nil {
			t.Fatal(err)
		}
		_, err = got.Engine.(*jpengine.Engine).Predict(context.Background(), japanCase())
		if !errors.Is(err, enforce.ErrBlocked) {
			t.Fatalf("an unbound Japan send must be a privacy refusal, not a network call: %v", err)
		}
		if g := tp.rt.Guarded(); len(g) != 1 || g[0] != "model:japan" {
			t.Fatalf("guarded = %v", g)
		}
	})
	t.Run("fake provider", func(t *testing.T) {
		tp := newTestPrivacy(t)
		got, err := japanAuthority(config.Config{LLMProvider: config.ProviderFake, JapanEngine: true}, nil, meter, tp.rt, quiet())
		if err != nil {
			t.Fatal(err)
		}
		eng := got.Engine.(*jpengine.Engine)
		if _, err := eng.Predict(context.Background(), japanCase()); !errors.Is(err, enforce.ErrBlocked) {
			t.Fatalf("unbound: %v", err)
		}
		if _, err := eng.Predict(tp.ctx(t, "case_japan0000001"), japanCase()); err != nil {
			t.Fatalf("a bound operation passes the guard: %v", err)
		}
	})
}
