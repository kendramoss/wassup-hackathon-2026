package mcpserver

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

func TestProtectedRendererHasOnlyMiddlewareProductionCaller(t *testing.T) {
	files, e := os.ReadDir(".")
	if e != nil {
		t.Fatal(e)
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".go") || strings.HasSuffix(file.Name(), "_test.go") {
			continue
		}
		tree, e := parser.ParseFile(token.NewFileSet(), file.Name(), nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn, ok := call.Fun.(*ast.Ident)
			if ok && (fn.Name == "renderProtectedTool" || fn.Name == "renderProtectedResource") && file.Name() != "privacy.go" {
				t.Errorf("unapproved text renderer caller %s", file.Name())
			}
			return true
		})
	}
}
