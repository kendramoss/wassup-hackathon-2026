package httpapi

import (
	"bytes"
	"encoding/json"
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
	pic := testPNG(t, 64, 48)
	body, ct := mediaBody(t, []upload{{"private-name.png", "image/png", pic}}, nil)
	code, out := postMedia(t, hs, body, ct)
	if code != 200 {
		t.Fatalf("status %d %v", code, out)
	}
	calls := raw.Calls()
	if len(calls) != 1 {
		t.Fatalf("%d raw model calls", len(calls))
	}
	payload, _ := json.Marshal(calls[0])
	for _, leak := range []string{"Oddleigh", "contact@example.test", secret, "private-name"} {
		if strings.Contains(string(payload), leak) {
			t.Errorf("%q reached the raw model boundary", leak)
		}
	}
	for _, m := range calls[0].Messages {
		if len(m.Parts) != 0 {
			t.Fatal("original media bytes were sent as model parts")
		}
	}
	// AMENDMENT 2: "Contact" before the table taints its region; the part name
	// is tokenized (documented utility loss), the country stays.
	if !strings.Contains(string(payload), "| Vietnam") || strings.Contains(string(payload), "Cotton shirt") {
		t.Errorf("legal value lost or part name sent from a tainted region: %s", payload)
	}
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
	if code != 200 {
		t.Fatalf("status %d %v", code, out)
	}
	calls := raw.Calls()
	if len(calls) != 1 {
		t.Fatalf("%d raw calls", len(calls))
	}
	payload, _ := json.Marshal(calls[0])
	for _, leak := range []string{"Quillfeather", mediatest.HiddenText, mediatest.WhiteText, mediatest.OffLayerText, mediatest.MetaMarker, mediatest.AttachMarker, "sourcing.pdf", "%PDF"} {
		if bytes.Contains(payload, []byte(leak)) {
			t.Errorf("%q reached the raw model boundary", leak)
		}
	}
	// AMENDMENT 2: the printed party column taints the table region, so cells
	// that are not closed-domain values (a part name, a code) are tokenized.
	if bytes.Contains(payload, []byte("Battery pack")) {
		t.Error("a part name was sent from a tainted region")
	}
	for _, keep := range []string{"HTS 8467.21.0030", "12,500", "Malaysia"} {
		if !bytes.Contains(payload, []byte(keep)) {
			t.Errorf("fact %q lost before the model", keep)
		}
	}
	for _, m := range calls[0].Messages {
		if len(m.Parts) != 0 {
			t.Fatal("original PDF sent as a model part")
		}
	}
}

// A labelled simulated OCR output in the exact layout dialect media.OCR emits.
// It tests the representation/enforcement seam only, not recognition accuracy.
func TestPrivacyMediaOCRPartyColumnNeverReachesTheRawRequest(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\nL1: Cordless drill parts list\nL2: Part | Supplier | Material | Country\nL3: Motor | Jordan Steel | Vietnam Cotton | China\nL4: Fan | (blank) | Thailand Wool | [unclear]\n=== FILE 1 PAGE 2 ===\nL1: Part | Material\nL2: Cord | Jordan Steel"
	hs, raw := privacyMediaHarness(t, &simulatedOCR{text: text})
	body, ct := mediaBody(t, []upload{{"a.png", "image/png", testPNG(t, 64, 48)}}, nil)
	if code, out := postMedia(t, hs, body, ct); code != 200 {
		t.Fatalf("status %d %v", code, out)
	}
	calls := raw.Calls()
	if len(calls) != 1 {
		t.Fatalf("%d raw calls", len(calls))
	}
	var content string
	for _, m := range calls[0].Messages {
		if len(m.Parts) != 0 {
			t.Fatal("original media parts were sent")
		}
		content += m.Content
	}
	// AMENDMENT 2: the Supplier header taints the page-1 region, so every
	// non-closed cell is tokenized (parts, materials); countries and the
	// missing-cell markers stay.
	for _, keep := range []string{"| China", "[unclear]", "(blank)"} {
		if !strings.Contains(content, keep) {
			t.Errorf("fact %q lost before the model: %q", keep, content)
		}
	}
	for _, gone := range []string{"Jordan Steel", "Vietnam Cotton", "Thailand Wool", "Motor"} {
		if strings.Contains(content, gone) {
			t.Errorf("%q reached the raw request: %q", gone, content)
		}
	}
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
	if code, out := postMedia(t, hs, body, ct); code != 200 {
		t.Fatalf("status %d %v", code, out)
	}
	calls := raw.Calls()
	if len(calls) != 1 {
		t.Fatalf("%d raw calls", len(calls))
	}
	var content string
	for _, m := range calls[0].Messages {
		if len(m.Parts) != 0 {
			t.Fatal("original media parts were sent")
		}
		content += m.Content
	}
	if strings.Contains(content, "Jordan Steel") {
		t.Fatalf("a supplier value reached the raw request: %q", content)
	}
	// AMENDMENT 2: the whole run of table lines is one tainted region, so no
	// free-text cell of it is sent.
	for _, gone := range []string{"Vietnam Cotton", "Thailand Wool", "Motor", "Cord", "Fan"} {
		if strings.Contains(content, gone) {
			t.Fatalf("%q reached the raw request: %q", gone, content)
		}
	}
}

func TestPrivacyMediaNumberedSupplierDataDoesNotEndTheSupplierColumn(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\nL1: Part | Supplier\nL2: Motor | Quartz Ridge\nL3: Item 7 | Source 19\nL4: Cord | Jordan Steel"
	hs, raw := privacyMediaHarness(t, &simulatedOCR{text: text})
	body, ct := mediaBody(t, []upload{{"a.png", "image/png", testPNG(t, 64, 48)}}, nil)
	if code, out := postMedia(t, hs, body, ct); code != 200 {
		t.Fatalf("status %d %v", code, out)
	}
	calls := raw.Calls()
	if len(calls) != 1 {
		t.Fatalf("%d raw calls", len(calls))
	}
	payload, _ := json.Marshal(calls[0])
	for _, m := range calls[0].Messages {
		if len(m.Parts) != 0 {
			t.Fatal("original media parts were sent")
		}
	}
	for _, leak := range []string{"Jordan Steel", "Quartz Ridge"} {
		if strings.Contains(string(payload), leak) {
			t.Fatalf("%q escaped the raw-model boundary: %s", leak, payload)
		}
	}
}
