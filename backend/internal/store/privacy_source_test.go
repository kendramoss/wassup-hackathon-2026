package store

import (
	"context"
	"testing"
	"time"
)

func TestPrivacyFileUsesVersionedWritesAndSafeHeaders(t *testing.T) {
	ctx := context.Background()
	f, err := NewFile(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Put(ctx, Case{ID: "file-private", Owner: "owner", Facts: "Cotton"}); err != nil {
		t.Fatal(err)
	}
	h, err := f.PrivacyHeader(ctx, "file-private")
	if err != nil || h.SourceVersion != 1 {
		t.Fatalf("%+v %v", h, err)
	}
	bound := WithPrivacyWrite(ctx, h.ID, h.SourceVersion, func(context.Context) error { return nil })
	_, err = f.Update(ctx, h.ID, func(c *Case) error { c.Facts = "Wool"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Update(bound, h.ID, func(c *Case) error { return nil }); err == nil {
		t.Fatal("stale file output committed")
	}
	called := false
	f.SetPrivacyDeleteHook(func(context.Context, string) error { called = true; return nil })
	if err = f.Delete(ctx, h.ID); err != nil || !called {
		t.Fatalf("delete %v %v", called, err)
	}
}

func TestPrivacyLateWritesAndRetentionDeletionAreGuarded(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	_ = m.Put(ctx, Case{ID: "late-write", Facts: "Cotton"})
	h, _ := m.PrivacyHeader(ctx, "late-write")
	bound := WithPrivacyWrite(ctx, h.ID, h.SourceVersion, func(context.Context) error { return nil })
	_, _ = m.Update(ctx, h.ID, func(c *Case) error { c.Facts = "Wool"; return nil })
	if _, err := m.Update(bound, h.ID, func(c *Case) error { c.Prediction.DecisiveStep = "late"; return nil }); err == nil {
		t.Fatal("stale output committed")
	}
	tombstone := false
	m.SetPrivacyDeleteHook(func(context.Context, string) error { tombstone = true; return nil })
	if err := m.Delete(ctx, h.ID); err != nil || !tombstone {
		t.Fatalf("deletion bypassed privacy: %v", err)
	}
}

func TestPrivacySourceVersionTracksInputsNotModelOutputs(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	if err := m.Put(ctx, Case{ID: "source-version", Owner: "owner", Facts: "Cotton from Vietnam"}); err != nil {
		t.Fatal(err)
	}
	h, err := m.PrivacyHeader(ctx, "source-version")
	if err != nil {
		t.Fatal(err)
	}
	if h.SourceVersion != 1 || h.Owner != "owner" {
		t.Fatalf("initial header %+v", h)
	}
	_, err = m.Update(ctx, h.ID, func(c *Case) error { c.UpdatedAt = time.Now(); c.Prediction.DecisiveStep = "model answer"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := m.PrivacyHeader(ctx, h.ID)
	if h2.SourceVersion != h.SourceVersion {
		t.Fatal("model output bumped source")
	}
	for _, change := range []func(*Case){func(c *Case) { c.Facts = "Cotton from Thailand" }, func(c *Case) { c.Facts = "Cotton from Vietnam" }, func(c *Case) { c.Answers = []Answer{{Question: "Contact?", Answer: "fictional"}} }, func(c *Case) { c.Chat = []ChatTurn{{Question: "What about Mexico?"}} }} {
		_, err = m.Update(ctx, h.ID, func(c *Case) error { change(c); return nil })
		if err != nil {
			t.Fatal(err)
		}
		next, _ := m.PrivacyHeader(ctx, h.ID)
		if next.SourceVersion != h2.SourceVersion+1 {
			t.Fatalf("source version %d after %d", next.SourceVersion, h2.SourceVersion)
		}
		h2 = next
	}
}
