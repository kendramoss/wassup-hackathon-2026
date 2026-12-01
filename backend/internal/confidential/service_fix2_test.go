package confidential_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

func TestNegativeContextEntriesFailTypedNotPanic(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, _ := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	ref := res.Context
	ref.Entries = -1
	if _, err := e.svc.OpenContext(context.Background(), alice("t1"), ref, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("negative entries: %v", err)
	}
	ref.Entries = res.Context.Entries + 5
	if _, err := e.svc.OpenContext(context.Background(), alice("t1"), ref, confidential.PurposeCustomerWorkflow); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("too many entries: %v", err)
	}
}

func TestUnregisteredFunctionalIDsNeverPassRaw(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	in := sampleProduct()
	in.Components[0].Group = "zanthe"
	in.Operations[0].Group = "zanthe"
	in.Plants[0].Capabilities = []string{"final_assembly", "zanthe"}
	var out domain.Product
	res, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.AllowFunctionalIDs("final_assembly", "motor_fan_assembly", "heating")
		var err error
		out, err = p.Product(in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	blob := out.Components[0].Group + out.Operations[0].Group + strings.Join(out.Plants[0].Capabilities, ",")
	if strings.Contains(blob, "zanthe") {
		t.Fatalf("a bare lowercase unregistered id passed raw: %s", blob)
	}
	if out.Components[0].Group != out.Operations[0].Group || out.Plants[0].Capabilities[1] != out.Components[0].Group {
		t.Fatal("one id must get one token across every field")
	}
	if out.Plants[0].Capabilities[0] != "final_assembly" || out.Components[1].Group != "motor_fan_assembly" {
		t.Fatalf("registered ids must pass unchanged: %+v", out.Plants[0].Capabilities)
	}
	if out.Plants[1].Capabilities[0] != "final_assembly" {
		t.Fatal("registered capability changed")
	}
	if res.Report.Replaced[confidential.ClassGroup] != 3 {
		t.Fatalf("report %+v", res.Report.Replaced)
	}
	back, err := e.svc.RestoreProduct(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out)
	if err != nil || back.Components[0].Group != "zanthe" || back.Plants[0].Capabilities[1] != "zanthe" {
		t.Fatalf("round trip: %v", err)
	}
	// empty stays empty
	var e2 domain.Product
	_, err = e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		var err error
		e2, err = p.Product(domain.Product{Name: "x", Components: []domain.Component{{Name: "y", MadeIn: "China"}}})
		return err
	})
	if err != nil || e2.Components[0].Group != "" {
		t.Fatalf("empty group must stay missing: %q %v", e2.Components[0].Group, err)
	}
}
