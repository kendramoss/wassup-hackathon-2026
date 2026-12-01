package httpapi

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"net/http/httptest"
	"testing"
)

func TestDetachedPrivacyWorkOwnsItsLease(t *testing.T) {
	d := Deps{Cases: store.NewMemory()}
	enableWorkflowPrivacy(t, &d)
	a := &api{d: d}
	r, end, _, err := a.beginPrivacy(httptest.NewRequest("POST", "/v1/products/family-check", nil), map[string]any{"text": "Cotton from Vietnam"})
	if err != nil {
		t.Fatal(err)
	}
	detached, finish, err := a.detachPrivacy(context.WithoutCancel(r.Context()))
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	end()
	raw := llm.FakeText("ok")
	model := d.Privacy.GuardModel(raw, "test")
	req := llm.Request{Model: "test", Messages: []llm.Message{{Role: llm.RoleUser, Content: "Cotton from Vietnam"}}}
	if _, err = model.Generate(detached, req); err != nil {
		t.Fatalf("parent End killed detached operation: %v", err)
	}
	finish()
	if _, err = model.Generate(detached, req); err == nil {
		t.Fatal("detached End did not release lease")
	}
}
