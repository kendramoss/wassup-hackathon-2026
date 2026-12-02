package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestPredictRejectsMeaninglessPartNamesBeforeEngine(t *testing.T) {
	for _, name := range []string{"???", "-", "123"} {
		t.Run(name, func(t *testing.T) {
			hs := newHarness(t, RegimeGeneral)
			body := fmt.Sprintf(`{"date":"2026-12-02","facts":"A heat gun assembled in Thailand.","product":{"name":"Heat gun","plants":[],"components":[{"name":%q,"made_in":"China"}],"operations":[]}}`, name)
			code, out := hs.do(t, "POST", "/v1/cases/predict", body)
			if code != http.StatusBadRequest {
				t.Fatalf("meaningless name accepted: %d %v", code, out)
			}
			if !strings.Contains(fmt.Sprint(out), "part 1") {
				t.Fatalf("error does not identify part: %v", out)
			}
		})
	}
}
