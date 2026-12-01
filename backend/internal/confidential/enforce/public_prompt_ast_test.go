package enforce_test

import (
	"go/ast"
	"testing"
)

// Only the server wires the public-text proof, and only into the AD/CVD scope
// reader; nothing else may mark prompt text as public (#1161).
func TestPublicPromptProofIsWiredOnlyIntoTheScopeReader(t *testing.T) {
	binds, sets := 0, 0
	for _, s := range sources(t) {
		ast.Inspect(s.file, func(n ast.Node) bool {
			member, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch member.Sel.Name {
			case "BindPublicText":
				binds++
				if s.rel != "cmd/server/main.go" {
					t.Errorf("unauthorized public-text proof use: %s:%s", s.rel, enclosing(s.file, member))
				}
			case "SetPublicBinder":
				sets++
				if s.rel != "cmd/server/main.go" {
					t.Errorf("unauthorized public-text binder: %s:%s", s.rel, enclosing(s.file, member))
				}
			}
			return true
		})
	}
	if binds != 1 || sets != 1 {
		t.Fatalf("expected one wiring of the public-text proof, got %d proof and %d binder uses", binds, sets)
	}
}
