package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/logsafe"
)

// #1238: every privacy refusal logs which one fired, by a fixed label, and
// tells the user in a sentence what to do next.
func TestPrivacyBlocksLogTheirReasonAndSayWhatToDo(t *testing.T) {
	for _, b := range privacyBlocks {
		t.Run(b.reason, func(t *testing.T) {
			var logs bytes.Buffer
			a := &api{d: Deps{Logger: slog.New(slog.NewTextHandler(&logs, nil))}}
			r := httptest.NewRequest(http.MethodPost, "/v1/cases/predict", nil)
			r.Pattern = "POST /v1/cases/predict"
			status, code, msg := a.errorFor(r, fmt.Errorf("wrapped: %w", b.err))
			if status != http.StatusUnprocessableEntity || code != "privacy_blocked" || msg != b.message {
				t.Fatalf("%d %s %q", status, code, msg)
			}
			if first := []rune(msg)[0]; !unicode.IsUpper(first) || !strings.HasSuffix(msg, ".") {
				t.Errorf("not a sentence: %q", msg)
			}
			if !strings.Contains(logs.String(), "privacy_reason="+b.reason) || !strings.Contains(logs.String(), "route=") {
				t.Errorf("log does not name the reason: %s", logs.String())
			}
			if strings.Contains(logs.String(), "wrapped") {
				t.Errorf("log carries the error text: %s", logs.String())
			}
		})
	}
}

// The production log policy keeps the label: nothing is masked or dropped.
func TestPrivacyBlockLogPassesTheLogPolicy(t *testing.T) {
	harnessLogger = slog.New(suiteHandler)
	defer func() { harnessLogger = nil }()
	before := suiteHandler.Stats()
	a := &api{d: Deps{Logger: harnessLogger}}
	r := httptest.NewRequest(http.MethodPost, "/v1/cases/predict", nil)
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, logsafe.RequestRef("", nil)))
	r.Pattern = "POST /v1/cases/predict"
	for _, b := range privacyBlocks {
		a.errorFor(r, b.err)
	}
	if after := suiteHandler.Stats(); after != before {
		t.Fatalf("the log policy masked or dropped the privacy block log: %+v", after)
	}
}

// A check that names a stored file the server no longer has says so, through
// the privacy boundary, instead of a generic refusal.
func TestMissingFileSaysUploadItAgain(t *testing.T) {
	keys := apikey.New(apikey.NewMemory())
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(llm.FakeText(emptyTextAnswer), "source-files")
		d.Extractor = extract.New(guarded, "m")
		d.Engine = &importCapture{m: guarded, base: &fakeEngine{conf: .97}}
	})
	key := issueSourceKey(t, keys, "owner")
	c, out := predictOn(t, hs, key, "src_"+strings.Repeat("a", 40), map[string]any{"family": "semiconductor_devices"})
	if c != http.StatusUnprocessableEntity || out["message"] != fileGoneMessage {
		t.Fatalf("missing file: %d %v", c, out)
	}
}
