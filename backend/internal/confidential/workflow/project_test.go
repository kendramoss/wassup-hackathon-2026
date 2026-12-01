package workflow

import (
	"context"
	"encoding/json"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"strings"
	"testing"
	"time"
)

func TestWholeWorkflowProjectionPreservesProductReferencesAndFacts(t *testing.T) {
	ctx := context.Background()
	kv := txstore.NewMemKV()
	cs := store.NewMemory()
	pol, _ := confidential.NewPolicy("product", 1, "processor-a", time.Minute)
	auth, _ := NewAuthority(kv, cs, pol, time.Now)
	if err := auth.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	st, _ := txstore.New(kv)
	rt, err := enforce.New(enforce.Config{Keys: confidential.Keyring{Current: "test", Keys: map[string][]byte{"test": []byte(strings.Repeat("x", 32))}}, Store: st, Pinger: st, Authorizer: auth, Detector: confidential.NewDetector(confidential.NewNER()), Now: time.Now, Policy: pol})
	if err != nil {
		t.Fatal(err)
	}
	p := confidential.Principal{Tenant: "tenant", Subject: "subject"}
	ctx = auth.WithAccess(ctx, p, func(context.Context, store.PrivacyHeader, confidential.Purpose) error { return nil })
	sc, err := auth.Begin(ctx, p, "pending-one", "input", true)
	if err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"facts": "Contact: Tarquin Oddleigh, contact@example.test. Cotton from Vietnam is woven in Thailand.", "product": map[string]any{"name": "Cloth", "plants": []any{map[string]any{"id": "private-plant", "name": "Oddleigh Factory", "country": "Thailand", "capabilities": []any{"weave"}}}, "components": []any{map[string]any{"name": "Cotton", "plant": "private-plant", "group": "weave", "made_in": "Vietnam"}}}}
	input["supplier_name"] = "qyx custom mill"
	input["contact_name"] = "wendell quillfeather"
	input["economics"] = map[string]any{"group_costs": map[string]any{"weave": map[string]any{"private-plant": float64(2500)}}, "operations": map[string]any{"groups": map[string]any{"weave": map[string]any{"plants": map[string]any{"private-plant": map[string]any{"capex_usd": float64(50)}}}}}}
	c, out, err := CompileValue(ctx, rt, p, sc, []string{"weave"}, input)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	text := string(b)
	for _, secret := range []string{"Oddleigh", "contact@example.test", "private-plant", "qyx custom mill", "wendell quillfeather"} {
		if strings.Contains(text, secret) {
			t.Fatalf("escaped %s", secret)
		}
	}
	for _, atom := range []string{"Thailand", "Vietnam", "weave"} {
		if !strings.Contains(text, atom) {
			t.Fatalf("lost %s: %s", atom, text)
		}
	}
	bound, op, err := rt.BindCompiled(ctx, p, confidential.PurposeCustomerWorkflow, c)
	if err != nil {
		t.Fatal(err)
	}
	defer op.End()
	if _, ok := enforce.OperationFrom(bound); !ok {
		t.Fatal("operation absent")
	}
	again, err := PrepareValue(bound, rt, []string{"weave"}, out)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(again)
	if string(after) != text {
		t.Fatal("preparing existing typed tokens minted tokens of tokens")
	}
}
