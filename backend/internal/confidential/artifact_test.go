package confidential_test

import (
	"context"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

func TestSourceArtifactIsSealedBoundAndAuthorized(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	grantAll(e, "t1", "c2")
	sc := scope("t1", "c1", 1)
	compileNote(t, e, alice("t1"), sc)
	a, err := e.svc.SealArtifact(context.Background(), alice("t1"), sc, confidential.PurposeCustomerWorkflow, "source", "private prepared source")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(a.Sealed, "private") {
		t.Fatal("artifact plaintext escaped")
	}
	out, err := e.svc.OpenArtifact(context.Background(), alice("t1"), sc, confidential.PurposeCustomerWorkflow, "source", a)
	if err != nil || out != "private prepared source" {
		t.Fatalf("roundtrip %q %v", out, err)
	}
	if _, err = e.svc.OpenArtifact(context.Background(), alice("t1"), scope("t1", "c2", 1), confidential.PurposeCustomerWorkflow, "source", a); err == nil {
		t.Fatal("moved artifact opened")
	}
	if _, err = e.svc.OpenArtifact(context.Background(), alice("t2"), sc, confidential.PurposeCustomerWorkflow, "source", a); err == nil {
		t.Fatal("foreign tenant opened artifact")
	}
}

func TestHumanValueRestoreIsCaseScopedAndNotModelAccessible(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	_, clean := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	input := map[string]any{"nested": []any{clean}, "amount": float64(15)}
	out, err := e.svc.RestoreValue(context.Background(), alice("t1"), "c1", confidential.PurposeHuman, input)
	if err != nil {
		t.Fatal(err)
	}
	restored := out.(map[string]any)["nested"].([]any)[0].(string)
	if restored != note {
		t.Fatalf("restore %q", restored)
	}
	if input["nested"].([]any)[0] != clean {
		t.Fatal("restoration mutated shared state")
	}
	if _, err = e.svc.RestoreValue(context.Background(), alice("t1"), "c1", confidential.PurposeMCPModel, input); err == nil {
		t.Fatal("model restored originals")
	}
}
