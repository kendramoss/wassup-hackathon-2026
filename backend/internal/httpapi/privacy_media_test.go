package httpapi

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media/mediatest"
)

const emptyMediaAnswer = `{"product":"X","components":[],"operations":[],"plants":[],"stated_component_count":null,"unreadable":[],"notes":[]}`

// privacyMediaHarness runs the real HTTP stack, the real privacy guard and a
// recording raw model; only the OCR preparer is supplied by the caller.
func privacyMediaHarness(t *testing.T, prep extract.Preparer) (harness, *llm.Fake) {
	t.Helper()
	raw := llm.FakeText(emptyMediaAnswer)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		x := extract.New(d.Privacy.GuardModel(raw, "media"), "m")
		if prep != nil {
			x = x.WithPreparer(prep)
		}
		d.MediaExtractor = x
	})
	return hs, raw
}

func TestPrivacyMediaImportSendsSanitizedTextNotPixels(t *testing.T) {
	prep := &simulatedOCR{text: "=== FILE 1 PAGE 1 ===\nL1: Contact: Tarquin Oddleigh at contact@example.test\nL2: Part | Country\nL3: Cotton shirt | Vietnam"}
	hs, raw := privacyMediaHarness(t, prep)
	body, ct := mediaBody(t, []upload{{"private-name.png", "image/png", testPNG(t, 64, 48)}}, nil)
	code, out := postMedia(t, hs, body, ct)
	assertTabularRefusal(t, code, out, raw)
}

func TestPrivacyMediaImportRefusesWithoutLocalPreparation(t *testing.T) {
	hs, raw := privacyMediaHarness(t, nil)
	body, ct := mediaBody(t, []upload{{"a.png", "image/png", testPNG(t, 64, 48)}}, nil)
	code, out := postMedia(t, hs, body, ct)
	if code != 503 || mediaErrCode(out) != "ocr_unavailable" || len(raw.Calls()) != 0 {
		t.Fatalf("status %d %v, raw calls %d", code, out, len(raw.Calls()))
	}
}

func TestPrivacyMediaImportRefusesUnreadableMediaBeforeAnyModelCall(t *testing.T) {
	hs, raw := privacyMediaHarness(t, &simulatedOCR{err: &media.PrepareError{Code: media.CodeUnreadable}})
	body, ct := mediaBody(t, []upload{{"a.png", "image/png", testPNG(t, 64, 48)}}, nil)
	code, out := postMedia(t, hs, body, ct)
	if code != 422 || mediaErrCode(out) != "unreadable_media" || len(raw.Calls()) != 0 {
		t.Fatalf("status %d %v, raw calls %d", code, out, len(raw.Calls()))
	}
	if strings.Contains(mustJSON(out), "tesseract") {
		t.Fatal("tool name in the public answer")
	}
}

// AMENDMENT 3: untyped table text that names a supplier or contact is refused
// whole, before any provider call, with the fixed user-facing message.
func assertTabularRefusal(t *testing.T, code int, out map[string]any, raw *llm.Fake) {
	t.Helper()
	msg, _ := out["message"].(string)
	if e, ok := out["error"].(map[string]any); ok {
		msg, _ = e["message"].(string)
	}
	if code != 422 || mediaErrCode(out) != "privacy_blocked" || msg != "A table here lists suppliers or contacts, and we couldn't leave them out safely. A check doesn't need them: delete those details and try again." {
		t.Fatalf("status %d %v: want the typed table refusal", code, out)
	}
	if n := len(raw.Calls()); n != 0 {
		t.Fatalf("%d raw model calls followed the refusal", n)
	}
}

func mediaErrCode(out map[string]any) string {
	if e, ok := out["error"].(map[string]any); ok {
		c, _ := e["code"].(string)
		return c
	}
	c, _ := out["code"].(string)
	return c
}

// The same flow with the ACTUAL tesseract and pdftoppm: a printed PDF whose
// supplier name must be tokenised and whose rows must reach the model intact.
func TestPrivacyMediaImportWithRealOCR(t *testing.T) {
	for _, bin := range []string{"tesseract", "pdftoppm"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not installed here", bin)
		}
	}
	ocr, err := media.NewOCR(media.Config{TempDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	hs, raw := privacyMediaHarness(t, ocr)
	pdf := mediatest.BOMPDF(mediatest.Options{Party: "Wendell Quillfeather Industries", Hidden: true})
	body, ct := mediaBody(t, []upload{{"sourcing.pdf", "application/pdf", pdf}}, nil)
	code, out := postMedia(t, hs, body, ct)
	assertTabularRefusal(t, code, out, raw)
}

// A labelled simulated OCR output in the exact layout dialect media.OCR emits.
// It tests the representation/enforcement seam only, not recognition accuracy.
func TestPrivacyMediaOCRPartyColumnNeverReachesTheRawRequest(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\nL1: Cordless drill parts list\nL2: Part | Supplier | Material | Country\nL3: Motor | Jordan Steel | Vietnam Cotton | China\nL4: Fan | (blank) | Thailand Wool | [unclear]"
	hs, raw := privacyMediaHarness(t, &simulatedOCR{text: text})
	body, ct := mediaBody(t, []upload{{"a.png", "image/png", testPNG(t, 64, 48)}}, nil)
	code, out := postMedia(t, hs, body, ct)
	assertTabularRefusal(t, code, out, raw)
}

// Fix round 2 (N1): a table of label words never releases the earlier party
// column, because a private value can equal a label word. The Material table
// that follows a Supplier table therefore loses its Material column at the raw
// request (documented over-redaction); the Part column and every supplier
// value are as before.
func TestPrivacyMediaAdjacentTablesKeepTheEarlierPartyColumnProtectedAtTheRawRequest(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\nL1: Part | Supplier\nL2: Motor | Jordan Steel\nL3: Cord | Thailand Wool\nL4: Part | Material\nL5: Cord | Vietnam Cotton\nL6: Part | Supplier\nL7: Fan | Jordan Steel"
	hs, raw := privacyMediaHarness(t, &simulatedOCR{text: text})
	body, ct := mediaBody(t, []upload{{"a.png", "image/png", testPNG(t, 64, 48)}}, nil)
	code, out := postMedia(t, hs, body, ct)
	assertTabularRefusal(t, code, out, raw)
}

func TestPrivacyMediaNumberedSupplierDataDoesNotEndTheSupplierColumn(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\nL1: Part | Supplier\nL2: Motor | Quartz Ridge\nL3: Item 7 | Source 19\nL4: Cord | Jordan Steel"
	hs, raw := privacyMediaHarness(t, &simulatedOCR{text: text})
	body, ct := mediaBody(t, []upload{{"a.png", "image/png", testPNG(t, 64, 48)}}, nil)
	code, out := postMedia(t, hs, body, ct)
	assertTabularRefusal(t, code, out, raw)
}
