package placement

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"testing"
)

func TestPrivacyHeadersPreserveThePlacementBoundary(t *testing.T) {
	ctx := context.Background()
	m := store.NewMemory()
	_ = m.Put(ctx, store.Case{ID: "outside", DataRegion: "other", Owner: "owner"})
	wrapped := Wrap(m, Config{Region: "local"})
	h, ok := wrapped.(store.PrivacyHeaders)
	if !ok {
		t.Fatal("placement drops privacy header interface")
	}
	if _, err := h.PrivacyHeader(ctx, "outside"); err != store.ErrNotFound {
		t.Fatalf("outside header visible: %v", err)
	}
}
