package enforce_test

import (
	"go/ast"
	"testing"
)

func TestJapanPromptProofHasOnlyTheServerOwnedProducer(t *testing.T) {
	sites, selections := 0, 0
	for _, s := range sources(t) {
		ast.Inspect(s.file, func(n ast.Node) bool {
			member, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if member.Sel.Name == "ConfiguredFallbackModel" {
				selections++
				if s.rel != "internal/confidential/enforce/japan_prompt.go" || enclosing(s.file, member) != "BindJapanPrompt" {
					t.Errorf("unauthorized configured fallback selection: %s:%s", s.rel, enclosing(s.file, member))
				}
			}
			if member.Sel.Name != "BindJapanPrompt" {
				return true
			}
			sites++
			if s.rel != "internal/jpengine/jpengine.go" || enclosing(s.file, member) != "Predict" {
				t.Errorf("unauthorized prompt-proof producer: %s:%s", s.rel, enclosing(s.file, member))
			}
			return true
		})
	}
	if selections != 1 {
		t.Fatalf("expected exactly one trusted configured-selection inspector, got %d", selections)
	}
	if sites != 1 {
		t.Fatalf("expected exactly one trusted producer, got %d", sites)
	}
}
