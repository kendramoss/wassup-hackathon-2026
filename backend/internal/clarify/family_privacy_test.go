package clarify

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/confidentialtest"
)

// The family questions are written by this server and travel inside every
// saved case view. The untyped-tabular refusal reads each string of a view, so
// a question or the document it names must never read as a table row that
// names a party: that would refuse a whole case for our own wording.
func TestFamilyQuestionTextIsNeverRefusedAsAPartyTable(t *testing.T) {
	pol, err := confidential.NewPolicy("default", 1, "configured_processor", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	pols, err := confidential.NewPolicies(pol)
	if err != nil {
		t.Fatal(err)
	}
	auth := confidentialtest.NewAuthorizer()
	auth.Grant("t1", "alice", "c1", confidential.PurposeCustomerWorkflow)
	svc, err := confidential.NewService(confidential.Config{
		Keys:       confidential.Keyring{Current: "k1", Keys: map[string][]byte{"k1": []byte("0123456789abcdef0123456789abcdef-A")}},
		Store:      confidentialtest.NewMemStore(),
		Authorizer: auth,
		Policies:   pols,
		Detector:   confidential.NewDetector(confidential.NewNER()),
		Now:        confidentialtest.NewClock().Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for fam, qs := range familyQuestions {
		for _, q := range qs {
			for _, text := range []string{q.text, q.evidence} {
				checked++
				_, err := svc.Compile(context.Background(), confidential.Principal{Tenant: "t1", Subject: "alice"},
					confidential.Scope{Tenant: "t1", Case: "c1", Source: "src-1", SourceVersion: 1, Policy: confidential.PolicyRef{ID: "default", Version: 1}},
					confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
						_, err := p.Text(confidential.FieldFree, text)
						return err
					})
				if errors.Is(err, confidential.ErrTabularParty) {
					t.Errorf("%s/%s: %q is refused as a party table", fam, q.id, text)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no family question text was checked")
	}
}
