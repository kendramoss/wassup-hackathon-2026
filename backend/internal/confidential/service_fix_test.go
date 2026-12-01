package confidential_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

func TestF3ServiceRefusesAPatternOnlyDetector(t *testing.T) {
	e := newEnv(t)
	cfg := e.cfg
	cfg.Detector = confidential.NewDetector(nil)
	if _, err := confidential.NewService(cfg); err == nil {
		t.Fatal("a service without the local NER must not be constructible")
	}
	cfg.Detector = confidential.NewDetector(confidential.NewNER())
	if _, err := confidential.NewService(cfg); err != nil {
		t.Fatal(err)
	}
	grantAll(e, "t1", "c1")
	res, _ := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	if !res.Report.NEREnabled {
		t.Fatal("the report must say the recognizer ran")
	}
}

func TestF4ModelFacingViewCannotReadOriginals(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	vt := reflect.TypeOf(res.View)
	for i := 0; i < vt.NumMethod(); i++ {
		switch vt.Method(i).Name {
		case "Has", "Lookup", "Len", "CheckTokens", "FindKnown":
		default:
			t.Errorf("model-facing View exposes method %s", vt.Method(i).Name)
		}
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), "Tarquin") || strings.Contains(string(raw), "relay.example") {
		t.Fatalf("marshalled Compiled holds originals: %s", raw)
	}
	hits := res.View.FindKnown("please email Tarquin Oddleigh directly; " + out)
	if len(hits) != 1 {
		t.Fatalf("known raw values in model output must be found, got %v", hits)
	}
	if len(res.View.FindKnown(out)) != 0 {
		t.Fatal("tokens are not raw hits")
	}
	_, v2, err := e.svc.OpenLease(context.Background(), alice("t1"), res.Lease.ID)
	if err != nil || len(v2.FindKnown("tarquin.oddleigh@relay.example.org")) != 1 {
		t.Fatalf("lease view: %v", err)
	}
}

func TestContextIdentityValidatesWithoutALease(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	grantAll(e, "t2", "c1")
	res, _ := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	ref := res.Context
	ns := ref.CacheNamespace()
	if strings.Contains(ns, "Tarquin") || ns == "" {
		t.Fatalf("namespace %q", ns)
	}
	other, _ := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	if other.Context.CacheNamespace() != ns {
		t.Fatal("same context and entries must share a cache namespace")
	}
	r2, _ := compileNote(t, e, alice("t2"), scope("t2", "c1", 1))
	if r2.Context.CacheNamespace() == ns {
		t.Fatal("tenants must not share a cache namespace")
	}
	ctx := context.Background()
	if v, err := e.svc.OpenContext(ctx, alice("t1"), ref, confidential.PurposeCustomerWorkflow); err != nil || v.Len() != ref.Entries {
		t.Fatalf("open: %v", err)
	}
	if _, err := e.svc.OpenContext(ctx, alice("t2"), ref, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("cross tenant: %v", err)
	}
	if _, err := e.svc.OpenContext(ctx, alice("t1"), ref, confidential.PurposeHuman); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("a human purpose must not open a model view: %v", err)
	}
	// source bump
	compileNote(t, e, alice("t1"), scope("t1", "c1", 2))
	if _, err := e.svc.OpenContext(ctx, alice("t1"), ref, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("superseded source: %v", err)
	}
	// policy bump
	p2, _ := confidential.NewPolicy("default", 2, "configured_processor", time.Minute)
	_ = e.pol.Publish(p2)
	if _, err := e.svc.OpenContext(ctx, alice("t2"), r2.Context, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("policy bump: %v", err)
	}
}

func TestContextIdentityGoesStaleOnDelete(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, _ := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	_ = e.svc.DeleteCase(context.Background(), alice("t1"), "t1", "c1")
	if _, err := e.svc.OpenContext(context.Background(), alice("t1"), res.Context, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("%v", err)
	}
}

type flakyAuth struct{ err error }

func (f flakyAuth) Authorize(context.Context, confidential.Principal, confidential.Scope, confidential.Purpose) error {
	return f.err
}

func TestAuthorizerOutageIsNotReportedAsDenial(t *testing.T) {
	e := newEnv(t)
	cfg := e.cfg
	cfg.Detector = confidential.NewDetector(confidential.NewNER())
	cfg.Authorizer = flakyAuth{err: errors.New("authz backend timeout")}
	svc, _ := confidential.NewService(cfg)
	_, err := svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { return nil })
	if confidential.Outcome(err) != "privacy_service_unavailable" || errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("outage: %v outcome %q", err, confidential.Outcome(err))
	}
	cfg.Authorizer = flakyAuth{err: confidential.ErrDenied}
	svc, _ = confidential.NewService(cfg)
	_, err = svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { return nil })
	if !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("denial: %v", err)
	}
}

func TestLeaseIsBoundToItsSubjectAndReleaseIsAuthorised(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	e.auth.Grant("t1", "bob", "c1", confidential.PurposeCustomerWorkflow)
	res, _ := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	bob := confidential.Principal{Tenant: "t1", Subject: "bob"}
	if _, _, err := e.svc.OpenLease(context.Background(), bob, res.Lease.ID); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("another subject opened the lease: %v", err)
	}
	if err := e.svc.ReleaseLease(context.Background(), bob, res.Lease.ID); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("another subject released the lease: %v", err)
	}
	if err := e.svc.ReleaseLease(context.Background(), alice("t1"), res.Lease.ID); err != nil {
		t.Fatal(err)
	}
	if e.store.Leases() != 0 {
		t.Fatal("lease not released")
	}
}

func TestAuthorizerMustEstablishSourceMembershipAndVersion(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	e.auth.RegisterSource("t1", "c1", "src-1", 3)
	run := func(sc confidential.Scope) error {
		_, err := e.svc.Compile(context.Background(), alice("t1"), sc, confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { return nil })
		return err
	}
	if err := run(scope("t1", "c1", 2)); err != nil {
		t.Fatalf("a known source at a minted version: %v", err)
	}
	other := scope("t1", "c1", 1)
	other.Source = "someone-elses-source"
	if err := run(other); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("a source that does not belong to the case: %v", err)
	}
	if err := run(scope("t1", "c1", 999)); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("a caller-invented source version must not stale older ones: %v", err)
	}
}

func TestCompileThatLosesToANewerSourceVersionIsStale(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	cs := &conflictStore{MemStore: e.store}
	cfg := e.cfg
	cfg.Store = cs
	svc, _ := confidential.NewService(cfg)
	cs.before = func() { compileNote(t, e, alice("t1"), scope("t1", "c1", 2)) }
	_, err := svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		_, err := p.Text(confidential.FieldFree, "ask tarquin.oddleigh@relay.example.org")
		return err
	})
	if !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("a superseded compile must not hand out a lease: %v", err)
	}
}

func TestDistinctPlantIDsDifferingByCaseOrSpacingStayDistinct(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	in := domain.Product{
		Name: "widget",
		Plants: []domain.Plant{
			{ID: "Hanoi-1", Name: "Acme Works", Country: "Vietnam"},
			{ID: "hanoi-1", Name: "ACME Works", Country: "Vietnam"},
			{ID: "hanoi-1 ", Name: "Acme  Works", Country: "Mexico"},
		},
		Components: []domain.Component{
			{Name: "a", MadeIn: "Vietnam", Plant: "Hanoi-1"},
			{Name: "b", MadeIn: "Vietnam", Plant: "hanoi-1"},
			{Name: "c", MadeIn: "Mexico", Plant: "hanoi-1 "},
		},
		Operations: []domain.Operation{{Name: "weld", Plant: "hanoi-1"}},
	}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	out, _ := compileProduct(t, e, in)
	if err := out.Validate(); err != nil {
		t.Fatalf("projection must stay a valid graph: %v", err)
	}
	if out.Plants[0].ID == out.Plants[1].ID || out.Plants[1].ID == out.Plants[2].ID || out.Plants[0].ID == out.Plants[2].ID {
		t.Fatal("distinct exact ids collapsed")
	}
	if out.Components[1].Plant != out.Plants[1].ID || out.Components[2].Plant != out.Plants[2].ID || out.Operations[0].Plant != out.Plants[1].ID {
		t.Fatal("references must follow their exact ids")
	}
	back, err := e.svc.RestoreProduct(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out)
	if err != nil || !reflect.DeepEqual(back, in) {
		t.Fatalf("exact round trip: %v\n%+v\n%+v", err, back, in)
	}
}

func TestF2TypedShieldsDoNotBypassDetection(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.Inventory().Add(confidential.ClassCompany, "smith_logistics")
		p.AllowFunctionalIDs("motor_fan_assembly")
		check := func(f confidential.Field, in string, wantKept bool) {
			got, err := p.Text(f, in)
			if err != nil {
				t.Errorf("%q: %v", in, err)
				return
			}
			if wantKept && got != in {
				t.Errorf("field %d: %q should pass, got %q", f, in, got)
			}
			if !wantKept && got == in {
				t.Errorf("field %d: %q must not pass as a typed value", f, in)
			}
		}
		check(confidential.FieldFunctionalID, "motor_fan_assembly", true)
		check(confidential.FieldFunctionalID, "smith_logistics", false)
		check(confidential.FieldValueUnit, "USD 62153 per 100 units", true)
		check(confidential.FieldValueUnit, "66.5%", true)
		// not a typed value: scanned as free text (nothing to redact here, but counted)
		if _, err := p.Text(confidential.FieldValueUnit, "100 Rosalind Venn"); err != nil {
			t.Error(err)
		}
		check(confidential.FieldCitation, "N355289", true)
		check(confidential.FieldCitation, "19 C.F.R. 102.21", true)
		check(confidential.FieldMarket, "us", true)
		check(confidential.FieldMarket, "rosalind.venn@relay.example.org", false)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Report.TypedFallbacks != 3 {
		t.Fatalf("fallbacks = %d", res.Report.TypedFallbacks)
	}
}

func TestF2BareNumbersAreNotCitations(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	var out domain.Case
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		var err error
		out, err = p.Case(domain.Case{ID: "case_1", Facts: "x", Exclude: []string{"5551234", "ref bob@relay.example.org"}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.Exclude[1], "relay.example") {
		t.Fatalf("exclude list leaked: %v", out.Exclude)
	}
}

func TestF2JurisdictionFieldsAreValidatedNotCopied(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	in := domain.Case{ID: "case_1", Facts: "f", Jurisdiction: &domain.Jurisdiction{
		Code: "rosalind.venn@relay.example.org", Source: "bob.venn@relay.example.org", Hint: "eu", Cue: "HMRC"}}
	var out domain.Case
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		var err error
		out, err = p.Case(in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	j := out.Jurisdiction
	if strings.Contains(j.Code+j.Source, "relay.example") || j.Hint != "eu" || j.Cue != "HMRC" {
		t.Fatalf("jurisdiction: %+v", j)
	}
}

func TestProjectorRejectsTokensItDidNotMint(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	_ = res
	again, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		_, err := p.Text(confidential.FieldFree, out)
		return err
	})
	if err != nil || again.View.Len() == 0 {
		t.Fatalf("a token this context minted passes through: %v", err)
	}
	_, err = e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		_, err := p.Text(confidential.FieldFree, "Author: Pellan Orwick [PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]")
		return err
	})
	if !errors.Is(err, confidential.ErrUnknownToken) {
		t.Fatalf("forged token in input must fail closed: %v", err)
	}
}
