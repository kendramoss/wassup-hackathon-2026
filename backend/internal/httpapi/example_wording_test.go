package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// A visitor who tries to change an example is told, in the site's words,
// to start a new check (#1084). The API names stay as they are.
func TestExampleEditRefusalWording(t *testing.T) {
	mem := store.NewMemory()
	hs := newHarnessWith(t, "substantial_transformation", func(d *Deps) { d.Cases = mem })
	if err := mem.Put(context.Background(), store.Case{ID: "case_example", Date: "2026-10-16", Pinned: true, UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	code, out := hs.do(t, "POST", "/v1/cases/case_example/answers", `{"answers":[{"question":"q","answer":"a"}]}`)
	if code != http.StatusForbidden || out["message"] != "this is an example; start a new check to change it" {
		t.Errorf("edit of an example = %d %v", code, out["message"])
	}
}
