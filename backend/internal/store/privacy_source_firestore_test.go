package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestPrivacySourceHeadersAndWriteGuardsOnFirestore(t *testing.T) {
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Skip("Firestore emulator required for actual case-source metadata transactions")
	}
	ctx := context.Background()
	f, err := NewFirestore(ctx, fmt.Sprintf("demo-source-%d", time.Now().UnixNano()), "")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = f.Put(ctx, Case{ID: "case-source", Owner: "opaque-owner", DataRegion: "test-region", Facts: "Cotton"}); err != nil {
		t.Fatal(err)
	}
	h, err := f.PrivacyHeader(ctx, "case-source")
	if err != nil || h.SourceVersion != 1 || h.Owner != "opaque-owner" || h.DataRegion != "test-region" {
		t.Fatalf("metadata %+v %v", h, err)
	}
	bound := WithPrivacyWrite(ctx, h.ID, h.SourceVersion, func(context.Context) error { return nil })
	_, err = f.Update(ctx, h.ID, func(c *Case) error { c.Facts = "Wool"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Update(bound, h.ID, func(c *Case) error { c.Prediction.DecisiveStep = "late result"; return nil }); !errors.Is(err, ErrPrivacySourceChanged) {
		t.Fatalf("stale write accepted: %v", err)
	}
	called := false
	f.SetPrivacyDeleteHook(func(context.Context, string) error { called = true; return nil })
	if err = f.Delete(ctx, h.ID); err != nil || !called {
		t.Fatalf("delete hook %v %v", called, err)
	}
}
