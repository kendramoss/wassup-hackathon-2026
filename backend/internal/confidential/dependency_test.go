package confidential

import (
	"os"
	"runtime/debug"
	"strings"
	"testing"
)

// TestDependencyPins keeps the vetted local NER pinned: exact versions, the
// go.sum content hashes recorded in DEPENDENCIES.md, and no replace directive
// that could swap the module or its embedded models.
func TestDependencyPins(t *testing.T) {
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile("../../go.sum")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile("DEPENDENCIES.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"github.com/jdkato/prose/v3 v3.3.2",
		"gopkg.in/neurosnap/sentences.v1 v1.0.6",
	} {
		if !strings.Contains(string(mod), want) {
			t.Errorf("go.mod does not pin %s", want)
		}
	}
	if strings.Contains(string(mod), "replace") {
		t.Error("go.mod must not replace the vetted NER modules")
	}
	for _, h := range []string{
		"github.com/jdkato/prose/v3 v3.3.2 h1:9UQrXy0jtQvCD/flF3lDGLwI85aYPzZQK4Weo9+cF3o=",
		"gopkg.in/neurosnap/sentences.v1 v1.0.6 h1:v7ElyP020iEZQONyLld3fHILHWOPs+ntzuQTNPkul8E=",
	} {
		if !strings.Contains(string(sum), h) {
			t.Errorf("go.sum is missing the vetted hash %q", h)
		}
		if !strings.Contains(string(doc), strings.Fields(h)[2][3:]) {
			t.Errorf("DEPENDENCIES.md does not record %q", h)
		}
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, d := range info.Deps {
			if d.Path == "github.com/jdkato/prose/v3" && (d.Version != "v3.3.2" || d.Replace != nil) {
				t.Errorf("built against %s (replace %v)", d.Version, d.Replace)
			}
		}
	}
}
