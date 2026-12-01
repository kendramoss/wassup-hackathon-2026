package confidential_test

import (
	"context"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpcorpus"
)

func TestJapanAgreementUsesAuthoritativeRegistryNotFunctionalGroupTokens(t *testing.T) {
	for code, name := range jpcorpus.AgreementNames {
		for _, value := range []string{code, name, strings.ToLower(code)} {
			t.Run(value, func(t *testing.T) {
				e := newEnv(t)
				grantAll(e, "t1", "c1")
				var out domain.Case
				_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
					var err error
					out, err = p.Case(domain.Case{ID: "c1", Facts: "Assembly in Vietnam.", Japan: &domain.JapanInput{Agreement: value, HS: "9113.90"}})
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
				if out.Japan.Agreement != value {
					t.Fatalf("authoritative agreement changed: %q -> %q", value, out.Japan.Agreement)
				}
			})
		}
	}
}

func TestJapanAgreementPrivatePlantNameSeedsLaterRawText(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		_, err := p.Product(domain.Product{Plants: []domain.Plant{{ID: "plant_a", Name: "JP-UK CEPA", Country: "Vietnam"}}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var out string
	_, err = e.svc.Prepare(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.SeedKnown()
		var err error
		out, err = p.Text(confidential.FieldFree, "Articles of Chapter 3 (Rules of origin) of the JP-UK CEPA are quoted from uk1.pdf as context for the Annex 3-B product specific rule.")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "JP-UK CEPA") {
		t.Fatal("known private plant name was omitted from the raw-send inventory")
	}
}

func TestJapanAgreementDoesNotWhitelistSameValueInPrivateRoles(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	var typed, private, malformed string
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.Inventory().Add(confidential.ClassCompany, "JP-UK CEPA")
		var err error
		typed, err = p.Text(confidential.FieldTradeAgreement, "JP-UK CEPA")
		if err != nil {
			return err
		}
		private, err = p.Text(confidential.FieldFree, "Company: JP-UK CEPA")
		if err != nil {
			return err
		}
		malformed, err = p.Text(confidential.FieldTradeAgreement, "JP-UK CEPA contact: person@example.test")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if typed != "JP-UK CEPA" || strings.Contains(private, "JP-UK CEPA") || strings.Contains(malformed, "person@example.test") {
		t.Fatalf("typed/private boundary invalid: %q %q %q", typed, private, malformed)
	}
}
