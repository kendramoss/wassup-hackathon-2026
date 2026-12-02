package workflow

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// #1210: a value PrepareValue tokenizes for the first time is in the bound
// operation's view, so precedent search can read the prepared text.
func TestPrepareValueTokensAreKnownToTheOperation(t *testing.T) {
	ctx := context.Background()
	kv := txstore.NewMemKV()
	pol, _ := confidential.NewPolicy("product", 1, "processor-a", time.Minute)
	auth, _ := NewAuthority(kv, store.NewMemory(), pol, time.Now)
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
	sc, err := auth.Begin(ctx, p, "pending-prepare", "input", true)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := CompileValue(ctx, rt, p, sc, nil, map[string]any{"facts": "Cotton from Vietnam is woven in Thailand."})
	if err != nil {
		t.Fatal(err)
	}
	bound, op, err := rt.BindCompiled(ctx, p, confidential.PurposeCustomerWorkflow, c)
	if err != nil {
		t.Fatal(err)
	}
	defer op.End()
	out, err := PrepareValue(bound, rt, nil, map[string]any{"facts": "The cloth is checked by Tarquin Oddleigh in Bangkok."})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "Oddleigh") || !confidential.TokenPattern.Match(b) {
		t.Fatalf("not projected: %s", b)
	}
	facts, _ := out.(map[string]any)["facts"].(string)
	if _, err := retrieval.SemanticQuery(bound, facts); err != nil {
		t.Fatalf("search refused the prepared text: %v", err)
	}
}
