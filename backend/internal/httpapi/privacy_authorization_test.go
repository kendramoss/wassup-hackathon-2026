package httpapi

import (
	"context"
	"errors"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"net/http/httptest"
	"testing"
)

type headerOnlyCases struct {
	*store.Memory
	privateReads int
}

func (c *headerOnlyCases) Get(ctx context.Context, id string) (store.Case, error) {
	c.privateReads++
	return c.Memory.Get(ctx, id)
}
func TestPrivacyDeniesHiddenCaseBeforeReadingItsPrivateFields(t *testing.T) {
	cs := &headerOnlyCases{Memory: store.NewMemory()}
	_ = cs.Put(context.Background(), store.Case{ID: "hidden", Owner: "different-owner", Facts: "Contact: Tarquin Oddleigh"})
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) { d.Cases = cs; d.CaseOwnership = true; enableWorkflowPrivacy(t, d) })
	code, _ := hs.do(t, "POST", "/v1/cases/hidden/ask", `{"question":"What changes origin?"}`)
	if code != 404 || cs.privateReads != 0 {
		t.Fatalf("status %d private reads %d", code, cs.privateReads)
	}
}
func TestPrivacyAccessCannotAcceptAnObservedNewerSourceHeader(t *testing.T) {
	cs := store.NewMemory()
	_ = cs.Put(context.Background(), store.Case{ID: "source-check", Facts: "Cotton"})
	before, _ := cs.PrivacyHeader(context.Background(), "source-check")
	d := Deps{Cases: cs}
	enableWorkflowPrivacy(t, &d)
	a := &api{d: d}
	r := httptest.NewRequest("GET", "/v1/cases/source-check", nil)
	r.Pattern = "GET /v1/cases/{id}"
	check := a.privacyAccess(r, principal{})
	_, _ = cs.Update(context.Background(), "source-check", func(c *store.Case) error { c.Facts = "Wool"; return nil })
	if err := check(context.Background(), before, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("observed newer source accepted: %v", err)
	}
}

func TestPrivacyRechecksAPIKeyRevocationAtTheActualSend(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	secret, key, err := keys.Issue(context.Background(), "privacy test", 100)
	if err != nil {
		t.Fatal(err)
	}
	var raw *llm.Fake
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		raw = llm.FakeText("ok")
		d.Family = &capturedFamily{model: d.Privacy.GuardModel(raw, "capture"), before: func() {
			if err := keys.Disable(context.Background(), key.ID); err != nil {
				t.Fatal(err)
			}
		}}
	})
	code, _ := hs.doAs(t, "POST", "/v1/products/family-check", `{"text":"Cotton from Vietnam"}`, map[string]string{"X-API-Key": secret})
	if code != 422 || len(raw.Calls()) != 0 {
		t.Fatalf("revoked key status %d raw sends %d", code, len(raw.Calls()))
	}
}
