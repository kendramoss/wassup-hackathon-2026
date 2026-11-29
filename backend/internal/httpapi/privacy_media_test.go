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
	if !strings.Contains(string(payload), "Cotton shirt | Vietnam") {
		t.Errorf("legal row lost: %s", payload)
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
	for _, keep := range []string{"3 | Battery pack | 1 | (blank) | P3 | 9.80", "HTS 8467.21.0030", "12,500", "Malaysia"} {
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
