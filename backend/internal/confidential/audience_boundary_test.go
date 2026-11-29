package confidential_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestHumanRestoreAndSourceImportHaveNarrowProductionCallers(t *testing.T) {
	allowed := map[string]string{"RestoreValue": "internal/httpapi/privacy_output.go", "RestoreText": "", "RestoreProduct": "", "RestoreCase": "", "WithModelAudience": "internal/mcpserver/server.go", "ImportSourceProjection": "internal/confidential/workflow/import.go", "SealArtifact": "internal/httpapi/privacy_sources.go", "OpenArtifact": "internal/httpapi/privacy_sources.go"}
	root := filepath.Clean("../..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		tree, e := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if e != nil {
			return e
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if expected, restricted := allowed[sel.Sel.Name]; restricted && rel != expected {
				t.Errorf("%s calls restricted %s", rel, sel.Sel.Name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
