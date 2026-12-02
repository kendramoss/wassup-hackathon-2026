package httpapi

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

type countedCaseReads struct {
	store.Cases
	headers store.PrivacyHeaders
	gets    int
}

func (c *countedCaseReads) PrivacyHeader(ctx context.Context, id string) (store.PrivacyHeader, error) {
	return c.headers.PrivacyHeader(ctx, id)
}

func (c *countedCaseReads) Get(ctx context.Context, id string) (store.Case, error) {
	c.gets++
	return c.Cases.Get(ctx, id)
}

func TestCaseFieldsReuseMatchingRequestPrivacyView(t *testing.T) {
	e := newPrivacyReadEnv(t)
	c := e.newCase(t, "case_read_reuse", "")
	c.Product = &domain.Product{Name: "Paper napkins", Components: []domain.Component{}}
	if err := e.cs.Put(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/v1/cases/"+c.ID, nil)
	req.Pattern = "GET /v1/cases/{id}"
	req.SetPathValue("id", c.ID)
	next, end, err := e.a.privacyView(req, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer end()
	counted := &countedCaseReads{Cases: e.a.d.Cases, headers: e.a.d.Cases.(store.PrivacyHeaders)}
	e.a.d.Cases = counted
	state := privacyStateOf(next.Context())
	if state == nil || state.snapshot == nil {
		t.Fatal("missing prepared snapshot")
	}
	e.a.caseFieldsBase(next, *state.snapshot)
	if counted.gets != 0 {
		t.Fatalf("case response repeated %d case reads after privacy preparation", counted.gets)
	}
}
