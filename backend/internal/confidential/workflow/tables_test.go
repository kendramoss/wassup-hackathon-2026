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
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

func tablesRuntime(t *testing.T) (context.Context, *enforce.Runtime, *Authority, confidential.Principal) {
	t.Helper()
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
	return ctx, rt, auth, p
}

func tableInput(facts string) map[string]any {
	return map[string]any{
		"facts": facts,
		"sheet_facts": map[string]any{"sheets": []any{}, "tables": []any{map[string]any{
			"file": float64(1), "part": float64(1), "source": "sheet",
			"rows": []any{
				map[string]any{"row": float64(1), "cells": []any{"Part", "Process", "Supplier", "Country"}},
				map[string]any{"row": float64(2), "cells": []any{"Housing", "Casting", "Bellweather Ostrander", "Norway"}},
			}}}},
	}
}

// The flattened text of a source that carries tables is never projected or
// sent: the model text is rendered from the projected cells, so a stale or
// forged text cannot disagree with the tables.
func TestTablesRegenerateFactsAndDropTheFlattenedText(t *testing.T) {
	ctx, rt, auth, p := tablesRuntime(t)
	sc, err := auth.Begin(ctx, p, "pending-one", "input", true)
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := CompileValue(ctx, rt, p, sc, nil, tableInput("L9: FORGED Zanzibar Quillfeather | Atlantis"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	got := string(b)
	for _, bad := range []string{"Zanzibar", "Quillfeather", "Atlantis", "Bellweather", "Ostrander"} {
		if strings.Contains(got, bad) {
			t.Fatalf("%q escaped: %s", bad, got)
		}
	}
	facts := out.(map[string]any)["facts"].(string)
	if !strings.Contains(facts, "L2: Housing | Casting | [COMPANY_") || !strings.HasSuffix(strings.TrimSpace(facts), "| Norway") {
		t.Fatalf("facts were not rendered from the projected tables: %q", facts)
	}
}

func TestTablesWithoutTablesKeepTheTextPath(t *testing.T) {
	ctx, rt, auth, p := tablesRuntime(t)
	sc, _ := auth.Begin(ctx, p, "pending-one", "input", true)
	_, out, err := CompileValue(ctx, rt, p, sc, nil, map[string]any{"facts": "Cotton from Vietnam, woven in Thailand."})
	if err != nil {
		t.Fatal(err)
	}
	if out.(map[string]any)["facts"] != "Cotton from Vietnam, woven in Thailand." {
		t.Fatalf("text path changed: %v", out)
	}
}

func TestTablesStoredInAnotherShapeAreRefusedWhole(t *testing.T) {
	for name, mutate := range map[string]func(map[string]any){
		"unknown field": func(m map[string]any) {
			m["sheet_facts"].(map[string]any)["tables"].([]any)[0].(map[string]any)["role"] = "country"
		},
		"unknown kind": func(m map[string]any) {
			m["sheet_facts"].(map[string]any)["tables"].([]any)[0].(map[string]any)["rows"].([]any)[1].(map[string]any)["kind"] = "preserve"
		},
		"free reason": func(m map[string]any) {
			m["sheet_facts"].(map[string]any)["tables"].([]any)[0].(map[string]any)["reason"] = []any{"Bellweather Ostrander"}
		},
		"not a list": func(m map[string]any) { m["sheet_facts"].(map[string]any)["tables"] = "Bellweather Ostrander" },
	} {
		t.Run(name, func(t *testing.T) {
			ctx, rt, auth, p := tablesRuntime(t)
			sc, _ := auth.Begin(ctx, p, "pending-one", "input", true)
			in := tableInput("x")
			mutate(in)
			if _, out, err := CompileValue(ctx, rt, p, sc, nil, in); err == nil {
				t.Fatalf("accepted: %v", out)
			}
		})
	}
}

// The projected tables are a fixed point of preparation: the typed values and
// the tokens survive a second pass in the same context unchanged.
func TestTablesProjectedTwiceAreStable(t *testing.T) {
	ctx, rt, auth, p := tablesRuntime(t)
	sc, _ := auth.Begin(ctx, p, "pending-one", "input", true)
	c, out, err := CompileValue(ctx, rt, p, sc, nil, tableInput("x"))
	if err != nil {
		t.Fatal(err)
	}
	bound, op, err := rt.BindCompiled(ctx, p, confidential.PurposeCustomerWorkflow, c)
	if err != nil {
		t.Fatal(err)
	}
	defer op.End()
	again, err := PrepareValue(bound, rt, nil, out)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(out)
	b, _ := json.Marshal(again)
	if string(a) != string(b) {
		t.Fatalf("second pass changed the tables:\n%s\n%s", a, b)
	}
}
