package workflow

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// A draft names its plan by move key, "group@plant+group@plant". The plan's
// to_plant is a plant token, so the key's plants must get the same tokens,
// also for a plant the product no longer lists (#1333): free-text detection
// only knows the product's current plants, and left the key unmatched.
func TestMoveKeyPlantsGetTheirPlantTokens(t *testing.T) {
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
	input := map[string]any{
		"product": map[string]any{"name": "Lamp", "plants": []any{map[string]any{"id": "current-plant", "name": "Current Works", "country": "Vietnam"}}, "components": []any{map[string]any{"name": "Board", "plant": "current-plant", "group": "weave", "made_in": "China"}}},
		"plan":    map[string]any{"plans": []any{map[string]any{"move": []any{map[string]any{"group": "weave", "to_plant": "person_u4cv_plant"}, map[string]any{"group": "weave", "to_plant": "current-plant"}}}}},
		"body":    map[string]any{"move_key": "weave@person_u4cv_plant+weave@current-plant", "plan_id": "weave@person_u4cv_plant", "target": "Vietnam"},
	}
	_, out, err := CompileValue(ctx, rt, p, sc, []string{"weave"}, input)
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	moves := m["plan"].(map[string]any)["plans"].([]any)[0].(map[string]any)["move"].([]any)
	gone := moves[0].(map[string]any)["to_plant"].(string)
	current := moves[1].(map[string]any)["to_plant"].(string)
	if !confidential.TokenPattern.MatchString(gone) || !confidential.TokenPattern.MatchString(current) {
		t.Fatalf("to_plant not tokenized: %q %q", gone, current)
	}
	body := m["body"].(map[string]any)
	if got, want := body["move_key"], "weave@"+gone+"+weave@"+current; got != want {
		t.Fatalf("move_key = %q, want %q (the plan's own keys)", got, want)
	}
	if got, want := body["plan_id"], "weave@"+gone; got != want {
		t.Fatalf("plan_id = %q, want %q", got, want)
	}
}
