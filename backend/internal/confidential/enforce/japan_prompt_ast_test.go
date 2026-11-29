package enforce_test

import (
	"go/ast"
	"testing"
)

func TestJapanPromptProofHasOnlyTheServerOwnedProducer(t *testing.T) {
	sites := 0
	for _, s := range sources(t) {
		ast.Inspect(s.file, func(n ast.Node) bool {
			member, ok := n.(*ast.SelectorExpr)
			if !ok || member.Sel.Name != "BindJapanPrompt" {
				return true
			}
			sites++
			if s.rel != "internal/jpengine/jpengine.go" || enclosing(s.file, member) != "Predict" {
				t.Errorf("unauthorized prompt-proof producer: %s:%s", s.rel, enclosing(s.file, member))
			}
			return true
		})
	}
	if sites != 1 {
		t.Fatalf("expected exactly one trusted producer, got %d", sites)
	}
}
