package enforce_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// This is the constructor and caller allowlist proof for raw model clients,
// patterned on logsafe's AST guard. It is ADDITIONAL proof: the runtime gate
// is the guard itself. It fails when new code constructs a raw provider client
// (or a Generate implementation) the server could reach, so a new path cannot
// slip in without an explicit entry here and a guard at the site.

const modulePath = "github.com/kendramoss/wassup-hackathon-2026/backend"

func backendRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("backend root not found: %v", err)
	}
	return root
}

type src struct {
	rel  string
	fset *token.FileSet
	file *ast.File
}

// sources parses every non-test Go file under the backend.
func sources(t *testing.T) []src {
	t.Helper()
	root := backendRoot(t)
	var out []src
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "testdata" || n == "vendor" || strings.HasPrefix(n, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, path)
		out = append(out, src{rel: filepath.ToSlash(rel), fset: fset, file: f})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) < 300 {
		t.Fatalf("only %d source files parsed; the walker is broken", len(out))
	}
	return out
}

// enclosing returns the name of the function declaration containing n.
func enclosing(f *ast.File, n ast.Node) string {
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Pos() <= n.Pos() && n.End() <= fd.End() {
			return fd.Name.Name
		}
	}
	return ""
}

func selector(e ast.Expr) (pkg, name string) {
	if se, ok := e.(*ast.SelectorExpr); ok {
		if id, ok := se.X.(*ast.Ident); ok {
			return id.Name, se.Sel.Name
		}
		return "", se.Sel.Name
	}
	return "", ""
}

type site struct {
	file, fn, what string
	pos            token.Pos
}

func (s site) String() string { return s.file + ":" + s.fn + " " + s.what }

func rawConstructions(s src) []site {
	var out []site
	ast.Inspect(s.file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if pkg, name := selector(x.Fun); pkg == "llm" && (name == "NewVertex" || name == "NewLiteLLM" || name == "FakeText") {
				out = append(out, site{s.rel, enclosing(s.file, x), "llm." + name, x.Pos()})
			} else if pkg == "genai" && name == "NewClient" {
				out = append(out, site{s.rel, enclosing(s.file, x), "genai.NewClient", x.Pos()})
			}
		case *ast.CompositeLit:
			if pkg, name := selector(x.Type); pkg == "llm" && (name == "Fake" || name == "Vertex" || name == "LiteLLM" || name == "FakeEmbedder") {
				out = append(out, site{s.rel, enclosing(s.file, x), "llm." + name + "{}", x.Pos()})
			}
		}
		return true
	})
	return out
}

// offlineTools never serve customers: they are evaluation, corpus and
// readiness commands and one capture helper. A new directory is not added by
// accident: it needs an entry here.
var offlineTools = []string{
	"cmd/corpus/", "cmd/eval/", "cmd/jpeval/", "cmd/mediacheck/", "cmd/specialistchallenge/", "cmd/tariffshift/",
	"cmd/textilerules/", "cmd/readiness-eval/", "internal/promptsnap/",
}

// serverSites are the only places the server process constructs a raw client.
// Each must be guarded: the function itself, or the single wrapper that is
// its only caller, calls GuardModel.
var serverSites = map[string]string{
	"cmd/server/main.go:newRawBase":       "newBase",
	"cmd/server/main.go:newEngineModel":   "newEngineModel",
	"cmd/server/main.go:newVerifierModel": "newVerifierModel",
	"cmd/server/japan.go:japanAuthority":  "japanAuthority",
}

func hasCall(f *ast.File, fn, method string) bool {
	found := false
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != fn || fd.Body == nil {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if _, name := selector(c.Fun); name == method {
					found = true
				}
			}
			return true
		})
	}
	return found
}

func TestRawProviderClientsAreConstructedOnlyAtGuardedSites(t *testing.T) {
	all := sources(t)
	byRel := map[string]src{}
	for _, s := range all {
		byRel[s.rel] = s
	}
	seen := map[string]bool{}
	for _, s := range all {
		if strings.HasPrefix(s.rel, "internal/llm/") {
			continue
		}
		for _, c := range rawConstructions(s) {
			if func() bool {
				for _, p := range offlineTools {
					if strings.HasPrefix(c.file, p) {
						return true
					}
				}
				return false
			}() {
				continue
			}
			key := c.file + ":" + c.fn
			wrapper, ok := serverSites[key]
			if !ok {
				t.Errorf("unguarded raw client construction: %s (add a guard at the site and an entry here)", c)
				continue
			}
			seen[key] = true
			if !hasCall(byRel[c.file].file, wrapper, "GuardModel") {
				t.Errorf("%s constructs a raw client but %s never calls GuardModel", key, wrapper)
			}
			if !siteIsGuarded(byRel[c.file].file, c) {
				t.Errorf("%s: the raw client built by %s is neither passed to GuardModel directly nor assigned to a variable that is, nor returned by a function whose only caller returns GuardModel", key, c.what)
			}
		}
	}
	for k := range serverSites {
		if !seen[k] {
			t.Errorf("allowlist entry %s no longer constructs a raw client; remove it", k)
		}
	}
	// newRawBase is reachable only through newBase.
	for _, s := range all {
		if !strings.HasPrefix(s.rel, "cmd/server/") {
			continue
		}
		ast.Inspect(s.file, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "newRawBase" && enclosing(s.file, c) != "newBase" {
					t.Errorf("%s: newRawBase called outside newBase", s.rel)
				}
			}
			return true
		})
	}
}

// callers of the trusted-construction functions, by file.
var restricted = map[string][]string{
	"GuardModel":               {"cmd/server/main.go", "cmd/server/japan.go"},
	"GuardEmbedder":            {},
	"WithQueryProjection":      {},
	"ProbeModel":               {"cmd/server/main.go", "cmd/server/privacy.go"},
	"BindPublic":               {},
	"NewConstantOnly":          {"cmd/server/privacy.go"},
	"PendingAuthorizer":        {"cmd/server/privacy.go"},
	"NewMemKV":                 {"cmd/server/privacy.go"},
	"ScopedBlobs":              {"cmd/server/main.go"},
	"NewMemo":                  {"cmd/server/main.go"},
	"RegisterWorkflowBindings": {"internal/httpapi/server.go"},
	"BindCompiled":             {"internal/httpapi/privacy_workflow.go"},
	"BindContext":              {"internal/httpapi/privacy_workflow.go"},
}

func TestTrustedConstructionIsUsedOnlyWhereAllowlisted(t *testing.T) {
	for _, s := range sources(t) {
		if strings.HasPrefix(s.rel, "internal/confidential/enforce/") || strings.HasPrefix(s.rel, "internal/confidential/txstore/") {
			continue
		}
		ast.Inspect(s.file, func(n ast.Node) bool {
			var name string
			switch x := n.(type) {
			case *ast.SelectorExpr:
				name = x.Sel.Name
			default:
				return true
			}
			allowed, ok := restricted[name]
			if !ok {
				return true
			}
			for _, a := range allowed {
				if a == s.rel {
					return true
				}
			}
			t.Errorf("%s uses %s, which is not allowlisted for this file (privacy construction is explicit)", s.rel, name)
			return true
		})
	}
}

func TestNoProductionCodeImportsTestUtilities(t *testing.T) {
	for _, s := range sources(t) {
		for _, imp := range s.file.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasSuffix(p, "/confidentialtest") && !strings.HasPrefix(s.rel, "internal/confidential/confidentialtest/") {
				t.Errorf("%s imports the test utilities %s", s.rel, p)
			}
		}
	}
}

func TestServerNeverConstructsAnUnguardedEmbedder(t *testing.T) {
	for _, s := range sources(t) {
		if !strings.HasPrefix(s.rel, "cmd/server/") {
			continue
		}
		ast.Inspect(s.file, func(n ast.Node) bool {
			if se, ok := n.(*ast.SelectorExpr); ok && (se.Sel.Name == "Embed" || se.Sel.Name == "Embedder" || se.Sel.Name == "FakeEmbedder") {
				t.Errorf("%s uses %s: any server embedder must be created through rt.GuardEmbedder (and added to the allowlist)", s.rel, se.Sel.Name)
			}
			return true
		})
	}
}

// Generate implementations that can be reached from the server binary. A new
// one (a second provider adapter, a router that calls out) must be listed.
var generateImplementers = map[string]bool{
	"internal/llm":                  true, // Vertex, LiteLLM, Fake (raw, constructed only at guarded sites) and the wrappers
	"internal/spend":                true, // metering wrapper
	"internal/confidential/enforce": true, // the guard and the probe marker
}

func TestOnlyKnownGenerateImplementationsAreReachableFromTheServer(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", "./cmd/server")
	cmd.Dir = backendRoot(t)
	out, err := cmd.Output()
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("go list is required for the reachability proof in CI: %v", err)
		}
		t.Skipf("go list unavailable (the proof is mandatory in CI): %v", err)
	}
	reach := map[string]bool{}
	for _, p := range strings.Fields(string(out)) {
		if rel, ok := strings.CutPrefix(p, modulePath+"/"); ok {
			reach[rel] = true
		}
	}
	if !reach["internal/llm"] || !reach["cmd/server"] && !reach["internal/httpapi"] {
		t.Fatalf("dependency listing looks wrong: %d packages", len(reach))
	}
	var bad []string
	for _, s := range sources(t) {
		dir := filepath.ToSlash(filepath.Dir(s.rel))
		if !reach[dir] {
			continue
		}
		for _, d := range s.file.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv == nil || fd.Name.Name != "Generate" || fd.Type.Params == nil || len(fd.Type.Params.List) != 2 {
				continue
			}
			if pkg, name := selector(fd.Type.Params.List[1].Type); name == "Request" && (pkg == "llm" || pkg == "") {
				if !generateImplementers[dir] {
					bad = append(bad, s.rel+": "+fd.Name.Name)
				}
			}
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Fatalf("model implementations reachable from the server that are not on the privacy allowlist: %v", bad)
	}
}

// siteIsGuarded is a SYNTACTIC proof for one construction site, not data-flow
// analysis: the constructed value is (a) a direct argument of a GuardModel
// call, or (b) assigned to an identifier that is the first argument of a
// GuardModel call in the same function, or (c) returned from newRawBase whose
// only caller, newBase, returns a GuardModel call in every return statement.
// A function with an unguarded branch that reuses the same identifier would
// still pass (b); the dynamic tests in cmd/server cover the real wiring.
func siteIsGuarded(f *ast.File, c site) bool {
	var fd *ast.FuncDecl
	for _, d := range f.Decls {
		if x, ok := d.(*ast.FuncDecl); ok && x.Name.Name == c.fn {
			fd = x
		}
	}
	if fd == nil || fd.Body == nil {
		return false
	}
	isGuardCall := func(n ast.Node) (*ast.CallExpr, bool) {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return nil, false
		}
		_, name := selector(call.Fun)
		return call, name == "GuardModel" && len(call.Args) >= 1
	}
	isConstruction := func(e ast.Expr) bool { // THIS construction site, not any in the function
		if u, ok := e.(*ast.UnaryExpr); ok {
			e = u.X
		}
		return e.Pos() == c.pos
	}
	guardedIdents := map[string]bool{}
	direct := false
	assigned := map[string]bool{}
	returned := false
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if call, ok := isGuardCall(n); ok {
			if isConstruction(call.Args[0]) {
				direct = true
			}
			if id, ok := call.Args[0].(*ast.Ident); ok {
				guardedIdents[id.Name] = true
			}
		}
		if as, ok := n.(*ast.AssignStmt); ok && len(as.Rhs) >= 1 && isConstruction(as.Rhs[0]) {
			if id, ok := as.Lhs[0].(*ast.Ident); ok {
				assigned[id.Name] = true
			}
		}
		if rs, ok := n.(*ast.ReturnStmt); ok && len(rs.Results) >= 1 && isConstruction(rs.Results[0]) {
			returned = true
		}
		return true
	})
	if direct {
		return true
	}
	for id := range assigned {
		if guardedIdents[id] {
			return true
		}
	}
	if returned && c.fn == "newRawBase" {
		for _, d := range f.Decls {
			if x, ok := d.(*ast.FuncDecl); ok && x.Name.Name == "newBase" {
				n := 0
				ok := true
				ast.Inspect(x.Body, func(m ast.Node) bool {
					if rs, isRet := m.(*ast.ReturnStmt); isRet {
						n++
						if len(rs.Results) == 0 {
							ok = false
						} else if _, g := isGuardCall(rs.Results[0]); !g {
							// `return nil, err` returns no client; only a first result that is not nil can be unguarded
							if id, isId := rs.Results[0].(*ast.Ident); !isId || id.Name != "nil" {
								ok = false
							}
						}
					}
					return true
				})
				return n > 0 && ok
			}
		}
	}
	return false
}
