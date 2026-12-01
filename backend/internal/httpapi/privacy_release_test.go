package httpapi

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"math"
	"net/http/httptest"
	"testing"
)

func storedLeases(t *testing.T, kv *txstore.MemKV) int {
	t.Helper()
	rows, err := kv.FindLE(context.Background(), txstore.ColLeases, "expires_ns", math.MaxInt64, 100)
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}
func TestHTTPCompletionReleasesStoredLeaseWithRealAuthority(t *testing.T) {
	var kv *txstore.MemKV
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) { kv = enableWorkflowPrivacy(t, d); d.Family = &fakeFamily{} })
	code, out := hs.do(t, "POST", "/v1/cases/predict", `{"facts":"Contact: Tarquin Oddleigh at contact@example.test. Cotton from Vietnam.","date":"2026-01-01"}`)
	if code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	if n := storedLeases(t, kv); n != 0 {
		t.Fatalf("HTTP completion left %d active stored leases", n)
	}
	id := out["id"].(string)
	code, out = hs.do(t, "POST", "/v1/cases/"+id+"/ask", `{"question":"What about Thailand?"}`)
	if code != 200 {
		t.Fatalf("ask %d %v", code, out)
	}
	if n := storedLeases(t, kv); n != 0 {
		t.Fatalf("own committed input change prevented release: %d", n)
	}
	rows, err := kv.FindLE(context.Background(), txstore.ColContexts, "revision", math.MaxInt64, 100)
	if err != nil || len(rows) == 0 {
		t.Fatalf("saved vocabulary disappeared: %d %v", len(rows), err)
	}
}
func TestCancelledParentAndDetachedCompletionReleaseIndependentStoredLeases(t *testing.T) {
	d := Deps{Cases: store.NewMemory()}
	kv := enableWorkflowPrivacy(t, &d)
	a := &api{d: d}
	parent, cancel := context.WithCancel(context.Background())
	r, end, _, err := a.beginPrivacy(httptest.NewRequest("POST", "/v1/products/family-check", nil).WithContext(parent), map[string]any{"text": "Cotton"})
	if err != nil {
		t.Fatal(err)
	}
	child, finish, err := a.detachPrivacy(context.WithoutCancel(r.Context()))
	if err != nil {
		t.Fatal(err)
	}
	if n := storedLeases(t, kv); n != 2 {
		t.Fatalf("before completion %d", n)
	}
	op, _ := enforce.OperationFrom(child)
	scope := op.Scope()
	cancel()
	end()
	end()
	if n := storedLeases(t, kv); n != 1 {
		t.Fatalf("parent End did not remove exactly its own lease: %d", n)
	}
	finish()
	finish()
	if n := storedLeases(t, kv); n != 0 {
		t.Fatalf("child End left %d leases", n)
	}
	if _, err = d.Privacy.Service().OpenContext(child, op.Principal(), op.Ref(), op.Purpose()); err != nil {
		t.Fatalf("saved map destroyed for %s: %v", scope.Case, err)
	}
}
