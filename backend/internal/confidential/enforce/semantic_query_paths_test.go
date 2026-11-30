package enforce_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/adjudicate"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/hts"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpengine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/verifier"
)

func TestSemanticQueryDirectLookupPathsPropagateProjectionRefusal(t *testing.T) {
	refusal := errors.New("test query authority refused")
	ctx := retrieval.WithQueryProjection(context.Background(), func(context.Context, string) (string, error) { return "", refusal })
	model := llm.FakeText(`{}`)
	date := time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC)
	caseInput := domain.Case{ID: "test", Facts: "Goods manufactured in Thailand and imported into Japan.", Date: date}
	t.Run("adjudication", func(t *testing.T) {
		a := adjudicate.New(model, nil, adjudicate.Options{})
		if _, err := a.Decide(ctx, caseInput, "Thailand"); !errors.Is(err, refusal) {
			t.Fatalf("authority error not propagated: %v", err)
		}
	})
	t.Run("verifier", func(t *testing.T) {
		local, err := verifier.NewLocal(nil, t.TempDir(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := local.Search(ctx, "steel", date, nil); !errors.Is(err, refusal) {
			t.Fatalf("authority error not propagated: %v", err)
		}
	})
	t.Run("japan", func(t *testing.T) {
		e, err := jpengine.NewDefault(model, "fake", jpengine.DefaultK)
		if err != nil {
			t.Fatal(err)
		}
		c := caseInput
		c.Japan = &domain.JapanInput{Agreement: "AJCEP", HS: "0901.11"}
		if _, err := e.Predict(ctx, c); !errors.Is(err, refusal) {
			t.Fatalf("authority error not propagated: %v", err)
		}
	})
	t.Run("product classification", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "public-test.txt"), []byte("steel made in Vietnam"), 0600); err != nil {
			t.Fatal(err)
		}
		index := &hts.Index{Rulings: []hts.Entry{{Ruling: "public-test", Date: "2024-01-01", HTS: []string{"8501.10.00"}}}}
		s, err := hts.New(model, "fake", index, dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Suggest(ctx, "steel"); !errors.Is(err, refusal) {
			t.Fatalf("authority error not propagated: %v", err)
		}
	})
	t.Run("part classification", func(t *testing.T) {
		p := hts.NewParts(model, "fake", &hts.PartIndex{}, nil, nil)
		prod := domain.Product{Components: []domain.Component{{Name: "steel"}}}
		if _, err := p.Suggest(ctx, prod, hts.PartsOptions{}); !errors.Is(err, refusal) {
			t.Fatalf("authority error not propagated: %v", err)
		}
	})
	if len(model.Calls()) != 0 {
		t.Fatal("a rejected semantic query reached a model")
	}
}
