package confidential_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// #1213: a parts list's plant cell whose words were read as a company comes
// back in the draft as "China Subassembly and [COMPANY_…]". Saving that draft
// tokenizes the plant name whole instead of refusing it as a forged token.
func TestPlantNameCarryingThisContextsTokenIsTokenizedWhole(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	first, _ := compileProduct(t, e, sampleProduct())
	tok := confidential.TokenPattern.FindString(first.Components[1].Name)
	if !strings.HasPrefix(tok, "[COMPANY_") {
		t.Fatalf("no company token minted: %q", first.Components[1].Name)
	}
	in := sampleProduct()
	in.Plants[0].Name = "Vietnam " + tok + " Works"
	out, _ := compileProduct(t, e, in)
	name := out.Plants[0].Name
	if !strings.HasPrefix(name, "[SITE_") || confidential.TokenPattern.FindString(name) != name {
		t.Fatalf("the plant name must be one site token: %q", name)
	}
	back, err := e.svc.RestoreProduct(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out)
	if err != nil {
		t.Fatal(err)
	}
	if back.Plants[0].Name != "Vietnam Quillmoor Industries Ltd. Works" {
		t.Fatalf("restored plant name %q", back.Plants[0].Name)
	}
}

func TestPlantNameCarryingAForgedTokenIsRefused(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	in := sampleProduct()
	in.Plants[0].Name = "Vietnam [COMPANY_" + strings.Repeat("a", 26) + "] Works"
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		_, err := p.Product(in)
		return err
	})
	if !errors.Is(err, confidential.ErrUnknownToken) {
		t.Fatalf("want ErrUnknownToken, got %v", err)
	}
}
