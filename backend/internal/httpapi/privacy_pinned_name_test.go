package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

var shownToken = regexp.MustCompile(`\[[A-Z]+_[a-z0-9]{26}\]`)

// Live on undelabs.dev: a signed-out visitor opening a pinned example saw
// privacy tokens ("[COMPANY_…] circuits (flip-chip)", "[PERSON_…]" part
// names). A pinned example is public data from published rulings: a person
// reading it in the browser sees it as written, signed in or not.
func TestPinnedExamplesAreShownAsWrittenToEveryBrowser(t *testing.T) {
	hs, _, mem := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
	})
	for i, demo := range mustDemos(t) {
		var in struct {
			Date    string          `json:"date"`
			Facts   string          `json:"facts"`
			Product *domain.Product `json:"product"`
		}
		if json.Unmarshal(demo.Predict, &in) != nil || in.Product == nil {
			continue
		}
		c := store.Case{ID: fmt.Sprintf("case_pinview%d", i), Date: in.Date, Facts: in.Facts, Product: in.Product, Pinned: true,
			DisplayName: demo.Title, CreatedAt: time.Now(), UpdatedAt: time.Now(),
			Prediction: domain.Prediction{Confidence: 0.9, CitedRulings: []string{"N333934"}}}
		if err := mem.Put(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		for _, who := range []map[string]string{user("zoe"), nil} {
			code, out := hs.doAs(t, "GET", "/v1/cases/"+c.ID, "", who)
			b, _ := json.Marshal(out)
			if code != 200 || shownToken.Match(b) {
				t.Errorf("%s as %v: %d %s", demo.ID, who, code, shownToken.FindAll(b, 3))
			}
		}
	}
}

// A case checked straight from an uploaded file, with no product name, was
// titled "=== FILE 1 SHEET 1 === COLUMNS: A…".
func TestTitleFromUploadedFileFacts(t *testing.T) {
	for in, want := range map[string]string{
		"=== FILE 1 SHEET 1 ===\nCOLUMNS: A | B\nL1: Line | Part no.\nL2: 1 | HG-1001":                              "Uploaded parts list",
		"=== FILE 1 PAGE 1 ===\nL1: Bill of materials - 12.5-amp heat gun, two fan speeds, 1500 W\nL2: Line | Part": "Bill of materials - 12.5-amp heat gun, two…",
		"A heat gun assembled in Thailand from Chinese parts.":                                                      "A heat gun assembled in Thailand from Chinese…",
	} {
		if got := titleWords(in, 8); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// A signed-out browser reading a pinned example compiles no projection: it
// is public, and compiling it took 3-9 s per example on undelabs.dev.
func TestSignedOutPinnedReadSkipsTheProjection(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	hs, _, mem := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
	})
	c := store.Case{ID: "case_fastpin", Date: "2026-01-01", Pinned: true, Facts: "Contact: Tarquin Oddleigh. Cotton from Vietnam woven in Thailand.", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := mem.Put(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/cases/case_fastpin", nil)
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("X-Unde-Privacy-View") != "human" || !strings.Contains(rec.Body.String(), "Oddleigh") {
		t.Fatalf("%d %q %.200s", rec.Code, rec.Header().Get("X-Unde-Privacy-View"), rec.Body)
	}
	code, out := hs.doAs(t, "GET", "/v1/cases/case_fastpin", "", user("signed-in-reader"))
	if code != 200 || !strings.Contains(stringMustJSON(out), "Oddleigh") {
		t.Fatalf("signed-in read %d", code)
	}
	req = httptest.NewRequest(http.MethodGet, "/v1/cases/case_fastpin", nil)
	req.Header.Set("X-API-Key", issueSourceKey(t, keys, "reader"))
	rec = httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "Oddleigh") {
		t.Fatalf("an API key read the example as written: %d", rec.Code)
	}
}
