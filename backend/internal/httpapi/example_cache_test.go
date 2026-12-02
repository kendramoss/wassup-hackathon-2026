package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

func TestPinnedExamplePageIsBuiltOncePerVersion(t *testing.T) {
	hs, _, mem := teamsHarness(t, func(d *Deps) { enableWorkflowPrivacy(t, d) })
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	facts := "Cotton from Vietnam woven in Thailand."
	put := func(name string, at time.Time) {
		c := store.Case{ID: "case_cachedpin", Date: "2026-01-01", Pinned: true, Facts: facts, DisplayName: name, CreatedAt: at, UpdatedAt: at}
		if err := mem.Put(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
	read := func(who string) string {
		code, out := hs.doAs(t, "GET", "/v1/cases/case_cachedpin", "", user(who))
		if code != 200 {
			t.Fatalf("%s read %d %v", who, code, out)
		}
		return stringMustJSON(out)
	}
	put("Cotton shirt", at)
	if !strings.Contains(read("first"), "Cotton shirt") {
		t.Fatal("first read")
	}
	put("Linen shirt", at)
	if c, _ := mem.Get(context.Background(), "case_cachedpin"); !c.UpdatedAt.Equal(at) {
		t.Skip("store stamps its own update time")
	}
	if !strings.Contains(read("second"), "Cotton shirt") {
		t.Fatal("the same version was built again")
	}
	put("Linen shirt", at.Add(time.Minute))
	if !strings.Contains(read("third"), "Linen shirt") {
		t.Fatal("an edited example was served from memory")
	}
}
