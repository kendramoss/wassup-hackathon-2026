package extract

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// stubPrep returns canned OCR text. It is SIMULATED OCR for exercising the
// extractor's contract; real-engine evidence lives in internal/media.
type stubPrep struct {
	out   media.Prepared
	err   error
	calls int
}

func (s *stubPrep) Prepare(_ context.Context, files []media.Input) (media.Prepared, error) {
	s.calls++
	return s.out, s.err
}

func TestExtractMediaSendsOnlyPreparedTextNeverTheFile(t *testing.T) {
	m := &mediaNameCapture{}
	prep := &stubPrep{out: media.Prepared{Text: "=== FILE 1 PAGE 1 ===\nL1: Part | Country\nL2: Motor | (blank)"}}
	f := png(800, 600)
	f.Data = append(f.Data, []byte("PRIVATE-PIXEL-AND-EXIF-MARKER")...)
	if _, err := New(m, "m").WithPreparer(prep).ExtractMedia(context.Background(), []File{f}, "", nil); err != nil {
		t.Fatal(err)
	}
	for _, msg := range m.request.Messages {
		if len(msg.Parts) != 0 {
			t.Fatalf("original media Parts reached the model request")
		}
	}
	b, _ := json.Marshal(m.request)
	if strings.Contains(string(b), "PRIVATE-PIXEL") {
		t.Fatalf("file bytes in request")
	}
	if !strings.Contains(m.request.Messages[0].Content, "L2: Motor | (blank)") {
		t.Fatalf("prepared layout missing from request: %q", m.request.Messages[0].Content)
	}
	if m.request.System == MediaSystemLegacy {
		t.Fatal("prompt still describes attached images")
	}
}

func TestExtractMediaWithoutPreparerRefusesBeforeAnyModelCall(t *testing.T) {
	m := &mediaNameCapture{}
	_, err := New(m, "m").ExtractMedia(context.Background(), []File{png(10, 10)}, "", nil)
	var pe *media.PrepareError
	if !errors.As(err, &pe) || pe.Code != media.CodeUnavailable {
		t.Fatalf("err = %v", err)
	}
	if m.request.Model != "" || len(m.request.Messages) != 0 {
		t.Fatal("a model call was made without a local preparer")
	}
}

func TestExtractMediaPreparationRefusalStopsBeforeTheModel(t *testing.T) {
	m := &mediaNameCapture{}
	prep := &stubPrep{err: &media.PrepareError{Code: media.CodeUnreadable}}
	_, err := New(m, "m").WithPreparer(prep).ExtractMedia(context.Background(), []File{png(10, 10)}, "", nil)
	var pe *media.PrepareError
	if !errors.As(err, &pe) || pe.Code != media.CodeUnreadable || len(m.request.Messages) != 0 {
		t.Fatalf("err = %v, request = %+v", err, m.request)
	}
}

func TestExtractMediaCarriesLocalCoverageLossIntoTheDraft(t *testing.T) {
	m := &mediaNameCapture{}
	prep := &stubPrep{out: media.Prepared{Text: "L1: ok", Unreadable: []media.Unreadable{{File: 1, Page: 1, What: "the page text could not be read with enough confidence"}, {File: 1, Page: 1, What: "row 4 has text that could not be read reliably"}}}}
	d, err := New(m, "m").WithPreparer(prep).ExtractMedia(context.Background(), []File{png(10, 10)}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Unreadable) != 2 || d.Unreadable[0].What != "the page text could not be read with enough confidence" {
		t.Fatalf("local coverage loss missing from draft: %+v", d.Unreadable)
	}
	if !strings.Contains(m.request.Messages[0].Content, "NOT READ") {
		t.Fatalf("the model was not told which places are missing: %q", m.request.Messages[0].Content)
	}
}

func simPrep() *stubPrep {
	return &stubPrep{out: media.Prepared{Text: "=== FILE 1 PAGE 1 ===\nL1: simulated OCR text"}}
}
