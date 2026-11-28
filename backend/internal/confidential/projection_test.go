package confidential_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

func sampleProduct() domain.Product {
	return domain.Product{
		Name:        "Brightwell travel kettle",
		Family:      "kitchen",
		Description: "Made for Quillmoor Industries Ltd.; contact Tarquin Oddleigh on +44 7700 900123. Origin: Vietnam under 8516.60.4000.",
		HTS:         "8516.60.4000",
		Plants: []domain.Plant{
			{ID: "quillmoor-hanoi-3fa9", Name: "Quillmoor Hanoi Works", Country: "Vietnam", Capabilities: []string{"motor_fan_assembly", "final_assembly"}},
			{ID: "mexico", Name: "Mexico", Country: "Mexico", Capabilities: []string{"final_assembly"}},
		},
		Components: []domain.Component{
			{Name: "heating element", MadeIn: "China", Plant: "", Group: "heating", HTS: "8516.80", HTSAlternatives: []string{"8516.90"}},
			{Name: "motor assembly for Quillmoor Industries Ltd.", MadeIn: "Vietnam", Plant: "quillmoor-hanoi-3fa9", Group: "motor_fan_assembly"},
			{Name: "housing", MadeIn: "Mexico", Plant: "mexico", Group: "final_assembly"},
		},
		Operations: []domain.Operation{
			{Name: "injection moulding", Plant: "quillmoor-hanoi-3fa9", Group: "final_assembly"},
			{Name: "final assembly", Plant: "mexico", Group: "final_assembly"},
		},
	}
}

func compileProduct(t *testing.T, e *env, pr domain.Product) (domain.Product, confidential.Compiled) {
	t.Helper()
	var out domain.Product
	res, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.AllowFunctionalIDs("motor_fan_assembly", "final_assembly", "heating")
		var err error
		out, err = p.Product(pr)
		return err
	})
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	return out, res
}

func TestProductGraphStaysConsistentAndRoundTrips(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	in := sampleProduct()
	out, _ := compileProduct(t, e, in)

	if err := out.Validate(); err != nil {
		t.Fatalf("projected graph must stay valid (every plant reference resolves): %v", err)
	}
	for _, pl := range out.Plants {
		if strings.Contains(pl.ID, "quillmoor") || strings.Contains(pl.ID, "3fa9") || strings.Contains(pl.Name, "Hanoi") {
			t.Fatalf("private plant id or name survived: %+v", pl)
		}
	}
	if out.Components[1].Plant != out.Plants[0].ID || out.Operations[0].Plant != out.Plants[0].ID || out.Operations[1].Plant != out.Plants[1].ID {
		t.Fatal("component and operation references must point at the projected plant ids")
	}
	if out.Components[0].Plant != "" {
		t.Fatal("a bought-in component has no plant and must stay empty")
	}
	if !reflect.DeepEqual(out.Plants[0].Capabilities, in.Plants[0].Capabilities) || out.Components[1].Group != "motor_fan_assembly" || out.Operations[1].Group != "final_assembly" {
		t.Fatal("functional groups must be preserved")
	}
	if out.Plants[0].Country != "Vietnam" || out.Components[0].MadeIn != "China" || out.Components[0].HTS != "8516.80" || out.Components[0].HTSAlternatives[0] != "8516.90" || out.HTS != "8516.60.4000" {
		t.Fatal("countries and tariff codes must be preserved")
	}
	if out.Plants[1].Name != "Mexico" {
		t.Fatalf("a plant label that is just its own country is the country, not private: %q", out.Plants[1].Name)
	}
	if !strings.Contains(out.Description, "Origin: Vietnam under 8516.60.4000.") {
		t.Fatalf("legal atoms in prose were lost: %s", out.Description)
	}
	for _, leak := range []string{"Quillmoor", "Tarquin", "Oddleigh", "7700"} {
		blob := out.Name + out.Description + out.Components[1].Name + out.Plants[0].Name
		if strings.Contains(blob, leak) {
			t.Fatalf("leak %q", leak)
		}
	}
	if out.Components[1].Name == in.Components[1].Name || !strings.HasPrefix(out.Components[1].Name, "motor assembly for [COMPANY_") {
		t.Fatalf("company in a component name must be tokenized consistently: %q", out.Components[1].Name)
	}

	back, err := e.svc.RestoreProduct(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, in) {
		t.Fatalf("round trip changed the product:\n%+v\n%+v", back, in)
	}
}

func TestSameCompanyGetsSameTokenAcrossFields(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	out, _ := compileProduct(t, e, sampleProduct())
	tok := confidential.TokenPattern.FindString(out.Description)
	if tok == "" || !strings.Contains(out.Components[1].Name, tok) && !strings.Contains(out.Description, "[COMPANY_") {
		t.Fatalf("expected a company token in description: %q", out.Description)
	}
	desc := confidential.TokenPattern.FindAllString(out.Description, -1)
	comp := confidential.TokenPattern.FindAllString(out.Components[1].Name, -1)
	if len(comp) != 1 || desc[0] != comp[0] {
		t.Fatalf("one company must keep one token: %v vs %v", desc, comp)
	}
}

func TestPlantNameEqualToAnotherCountryIsTokenizedAndFailsSafelyInProse(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	in := sampleProduct()
	in.Plants[1] = domain.Plant{ID: "mexico", Name: "Thailand", Country: "Mexico"}
	out, _ := compileProduct(t, e, func() domain.Product { p := in; p.Description = "assembled in Mexico"; return p }())
	if strings.Contains(out.Plants[1].Name, "Thailand") || out.Plants[1].Country != "Mexico" {
		t.Fatalf("private name must be tokenized and the country kept: %+v", out.Plants[1])
	}
	in.Description = "Origin Thailand"
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		_, err := p.Product(in)
		return err
	})
	if !errors.Is(err, confidential.ErrAmbiguousEntity) {
		t.Fatalf("a private label equal to a country in prose is ambiguous; want ErrAmbiguousEntity, got %v", err)
	}
}

func TestTypedFieldsAreValidatedNotTrusted(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	in := sampleProduct()
	in.Components[0].MadeIn = "Vietnam, ask rosalind.venn@relay.example.org"
	in.Components[0].HTS = "8516.80 attn Rosalind Venn rosalind.venn@relay.example.org"
	in.Components[0].Group = "heating rosalind.venn@relay.example.org"
	var out domain.Product
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		var err error
		out, err = p.Product(in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	c := out.Components[0]
	for _, f := range []string{c.MadeIn, c.HTS, c.Group} {
		if strings.Contains(f, "rosalind") || strings.Contains(f, "relay.example") {
			t.Fatalf("PII inside a nominal legal field survived: %q", f)
		}
	}
	if !strings.HasPrefix(c.MadeIn, "Vietnam, ask [EMAIL_") {
		t.Fatalf("the legal word around the PII is kept: %q", c.MadeIn)
	}
}

func TestTypedFallbacksAreCounted(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		if _, err := p.Text(confidential.FieldCountry, "Vietnam"); err != nil {
			return err
		}
		_, err := p.Text(confidential.FieldCountry, "not a country, bob@relay.example.org")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Report.TypedFallbacks != 1 || res.Report.Replaced[confidential.ClassEmail] != 1 {
		t.Fatalf("report = %+v", res.Report)
	}
}

func TestIdentifierLookalikesInTypedAndFreeFieldsSurvive(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	vals := map[confidential.Field]string{
		confidential.FieldValueUnit:   "USD 12345678901 per 500 units",
		confidential.FieldHTS:         "8516.60.4000",
		confidential.FieldEdition:     "HTSUS 2026 Revision 23",
		confidential.FieldMissingness: "not stated",
		confidential.FieldCitation:    "19 C.F.R. 102.21",
		confidential.FieldCountry:     "Indonesia/Malaysia",
	}
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		for f, v := range vals {
			got, err := p.Text(f, v)
			if err != nil {
				return err
			}
			if got != v {
				t.Errorf("field %d: %q changed to %q", f, v, got)
			}
		}
		got, err := p.Text(confidential.FieldFree, "Lot 202611290418; batch 00-1461610; CAS 58264-98-6; yield 66.5%")
		if got != "Lot 202611290418; batch 00-1461610; CAS 58264-98-6; yield 66.5%" {
			t.Errorf("lookalikes were altered: %q", got)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLegalMaterialNamesThatLookLikePeopleAndCompaniesSurvive(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	det := confidential.NewDetector(confidential.NewNER())
	cfg := e.cfg
	cfg.Detector = det
	svc, _ := confidential.NewService(cfg)
	text := "Kevlar yarn and Portland cement classified by U.S. Customs and Border Protection under the Harmonized Tariff Schedule; Bakelite housing from Hong Kong."
	var out string
	_, err := svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		var err error
		out, err = p.Text(confidential.FieldFree, text)
		return err
	})
	if err != nil || out != text {
		t.Fatalf("%v: %q", err, out)
	}
}

func TestDanglingPlantReferenceFailsClosed(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	in := sampleProduct()
	in.Components[2].Plant = "no-such-plant"
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		_, err := p.Product(in)
		return err
	})
	if !errors.Is(err, confidential.ErrDanglingRef) {
		t.Fatalf("want ErrDanglingRef, got %v", err)
	}
}

func TestCaseProjectionKeepsFunctionalIdentifiers(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	pr := sampleProduct()
	in := domain.Case{
		ID:           "case_01HXYZ",
		Facts:        "Submitted by Tarquin Oddleigh (tarquin.oddleigh@relay.example.org). Made in Vietnam.",
		Product:      &pr,
		Exclude:      []string{"N355289", "HQ H301234"},
		Jurisdiction: &domain.Jurisdiction{Code: "us", Source: "chosen", Cue: "mail to tarquin.oddleigh@relay.example.org"},
		Japan:        &domain.JapanInput{Agreement: "cptpp", HS: "8516.60"},
	}
	var out domain.Case
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeMCPModel, func(p *confidential.Projector) error {
		p.Inventory().Add(confidential.ClassPerson, "Tarquin Oddleigh")
		p.AllowFunctionalIDs("cptpp", "motor_fan_assembly", "final_assembly", "heating")
		var err error
		out, err = p.Case(in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.ID != in.ID || !reflect.DeepEqual(out.Exclude, in.Exclude) || out.Japan.Agreement != "cptpp" || out.Jurisdiction.Code != "us" || out.Japan.HS != "8516.60" {
		t.Fatalf("protocol identifiers changed: %+v", out)
	}
	if strings.Contains(out.Facts, "Tarquin") || strings.Contains(out.Jurisdiction.Cue, "relay.example") || !strings.Contains(out.Facts, "Made in Vietnam.") {
		t.Fatalf("facts/cue: %q %q", out.Facts, out.Jurisdiction.Cue)
	}
	back, err := e.svc.RestoreCase(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out)
	if err != nil || !reflect.DeepEqual(back, in) {
		t.Fatalf("case round trip: %v\n%+v\n%+v", err, back, in)
	}
}

func TestVocabularyGrowsAppendOnlyAndExistingTokensNeverChange(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	first, firstOut := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	var out string
	second, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.Inventory().Add(confidential.ClassPerson, "Tarquin Oddleigh")
		var err error
		out, err = p.Text(confidential.FieldFree, "new contact Wilhelmina Strangeways ws.person@relay.example.org and "+note)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.View.Len() <= first.View.Len() {
		t.Fatalf("view did not grow: %d -> %d", first.View.Len(), second.View.Len())
	}
	if !strings.HasSuffix(out, firstOut) {
		t.Fatalf("existing tokens changed meaning:\n%s\n%s", out, firstOut)
	}
}
