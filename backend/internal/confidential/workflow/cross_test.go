package workflow

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/cross"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"testing"
	"time"
)

type crossCapture struct {
	query string
	id    string
}

func (c *crossCapture) Search(_ context.Context, q string, _ time.Time, _ int) ([]cross.SearchHit, error) {
	c.query = q
	return nil, nil
}
func (c *crossCapture) Ruling(_ context.Context, id string) (cross.Ruling, error) {
	c.id = id
	return cross.Ruling{}, nil
}
func TestEveryPublicCROSSConsumerUsesOnlyValidatedFields(t *testing.T) {
	raw := &crossCapture{}
	c := PublicCROSS{Inner: raw}
	ctx := context.Background()
	if _, err := c.Search(ctx, "Contact private@example.test", time.Now(), 4); err == nil {
		t.Fatal("missing public projection accepted")
	}
	if raw.query != "" {
		t.Fatal("private query sent")
	}
	ctx = WithPublicProduct(ctx, &domain.Product{HTS: "5208.11"})
	if _, err := c.Search(ctx, "Contact private@example.test", time.Now(), 4); err != nil {
		t.Fatal(err)
	}
	if raw.query != "5208.11" {
		t.Fatal(raw.query)
	}
	if _, err := c.Ruling(ctx, "private@example.test"); err == nil {
		t.Fatal("private ruling argument sent")
	}
	if raw.id != "" {
		t.Fatal(raw.id)
	}
}
