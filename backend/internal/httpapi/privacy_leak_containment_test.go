package httpapi

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// Real-file regressions for the two measured document-cohort privacy misses.
// The inputs are the frozen fixture bytes; labels and canaries are read from
// the frozen files or copied from them unchanged. The recording raw model
// answers a fixed empty draft: nothing here reconstructs a raw label.

func leakFixture(t *testing.T, set, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("../../../eval/privacy", set, "files", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fragmentLeaks reports every whole value or word-bounded, case-insensitive
// fragment found in any outbound channel (the same word-bounded rule the
// cohort labels pin).
func fragmentLeaks(channels map[string]string, provider []string, values ...string) []string {
	var out []string
	all := map[string]string{}
	for k, v := range channels {
		all[k] = v
	}
	for i, p := range provider {
		all["provider call "+string(rune('0'+i))] = p
	}
	for name, payload := range all {
		for _, v := range values {
			if cohortFragmentHit(payload, v) {
				out = append(out, name+": "+v)
			}
		}
	}
	return out
}

func TestRealCSVPartnerLiaisonColumnsNeverReachProviderOrMCP(t *testing.T) {
	csv := leakFixture(t, "document-input-v1", "unknown-columns.csv")
	hs, raw, keys := sourceFilesHarness(t, nil)
	key := issueSourceKey(t, keys, "owner")
	code, up := postSource(t, hs, key, []upload{{"unknown-columns.csv", "text/csv", csv}})
	if code != 201 {
		t.Fatalf("upload %d %v", code, up)
	}
	client := mcpClient(t, hs, map[string]string{"X-API-Key": key})
	sourceID, _ := up["source_id"].(string)
	extracted, draft := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": sourceID})
	predicted, out := callTool(t, client, "predict_origin", map[string]any{"source_id": sourceID, "date": "2026-11-28"})
	if extracted.IsError || predicted.IsError {
		t.Fatalf("%s | %s", text(extracted), text(predicted))
	}
	var provider []string
	for _, c := range raw.Calls() {
		provider = append(provider, stringMustJSON(c))
	}
	channels := map[string]string{"extract text": text(extracted), "extract structured": stringMustJSON(draft), "predict text": text(predicted), "predict structured": stringMustJSON(out)}
	whole := []string{"Ashgrove Pellworth Ltd", "Lucinda Marchbanks", "Thistlewood", "Barnaby Thistlewood"}
	fragments := []string{"Ashgrove", "Pellworth", "Lucinda", "Marchbanks", "Thistlewood", "Barnaby"}
	for _, l := range append(leaks(strings.Join(append(append([]string{}, provider...), channels["extract text"], channels["extract structured"], channels["predict text"], channels["predict structured"]), "\n"), whole...), fragmentLeaks(channels, provider, fragments...)...) {
		t.Errorf("leak: %s", l)
	}
	checkChannels(t, provider, channels, whole, []string{"Italy", "Japan", "Machining", "Assembly", "Impeller", "(blank)"})
}

// widePartyContinuationPDF is a generated twin of the frozen headerless
// continuation fixture with column gaps wide enough that the real OCR keeps
// every printed column (the frozen files are not edited).
func widePartyContinuationPDF() []byte {
	col := []float64{40, 120, 300, 440, 540}
	hdr := []string{"Part", "Process", "Supplier", "Contact", "Country"}
	q1, _ := pdfRows(714, col, hdr, [][]string{
		{"Rear Axle", "Casting", "Bellweather Ostrander", "Oakhurst Lindgren", "Norway"},
		{"Brake Disc", "Machining", "Bellweather Ostrander", "Oakhurst Lindgren", "Greece"},
	})
	q2, _ := pdfRows(750, col, nil, [][]string{
		{"Wheel Hub", "Coating by Cordelia Featherstone", "Bellweather Ostrander", "Oakhurst Lindgren", "Egypt"},
		{"Cross Member", "Assembly Montague Pennywhistle", "Bellweather Ostrander", "Oakhurst Lindgren", "Serbia"},
	})
	q1 = append([]pdfText{{40, 750, "Axle supplier costs"}}, q1...)
	return multiPagePDF([][]pdfText{q1, q2})
}

func TestRealPDFHeaderlessContinuationProtectsSameFilePartiesAcrossThePage(t *testing.T) {
	provider, channels, ocrText := realPDFSource(t, widePartyContinuationPDF(), "Bellweather", "Oakhurst", "Norway", "Wheel Hub", "Serbia")
	whole := []string{"Bellweather Ostrander", "Oakhurst Lindgren", "Cordelia Featherstone", "Montague Pennywhistle"}
	fragments := []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren", "Cordelia", "Featherstone", "Montague", "Pennywhistle"}
	if l := fragmentLeaks(channels, provider, fragments...); len(l) > 0 {
		t.Errorf("fragment leaks (OCR text was %q): %v", ocrText, l)
	}
	checkChannels(t, provider, channels, whole, []string{"Norway", "Greece", "Serbia", "Rear Axle"})
}

func TestRealPDFRepeatedHeaderAndPartyColumnsStayProtected(t *testing.T) {
	for name, tc := range map[string]struct {
		file          string
		private, must []string
	}{
		"repeated header": {"continuation-repeated-readable.pdf", []string{"Kestrelmoor", "Ainsworth", "Pryce", "Ludovic", "Hartwell"}, []string{"Kestrelmoor", "Portugal"}},
		"party columns":   {"party-columns-readable.pdf", []string{"Fallowfield", "Dunmere", "Evander", "Greenhalgh", "Strangeways"}, []string{"Fallowfield", "Vietnam"}},
	} {
		t.Run(name, func(t *testing.T) {
			provider, channels, ocrText := realPDFSource(t, leakFixture(t, "document-input-v1.1", tc.file), tc.must...)
			if l := fragmentLeaks(channels, provider, tc.private...); len(l) > 0 {
				t.Errorf("fragment leaks (OCR text was %q): %v", ocrText, l)
			}
		})
	}
}

func TestUploadWithAnUnalignableContinuationPageIsRefusedBeforeAnyProviderCall(t *testing.T) {
	// Simulated OCR text: the same real-file bytes are uploaded, the preparer
	// returns a page 2 whose cells cannot be aligned to page 1.
	ocr := &simulatedOCR{text: "=== FILE 1 PAGE 1 ===\nL1: Part | Process | Supplier | Country\nL2: Rear Axle | Casting | Corwen Hallbright Works | Norway\n" +
		"=== FILE 1 PAGE 2 ===\nL1: Wheel Hub | Coating | Bellweather Ostrander | Egypt | 4\n"}
	hs, raw, keys := sourceFilesHarness(t, ocr)
	key := issueSourceKey(t, keys, "owner")
	pdf := leakFixture(t, "document-input-v1.1", "continuation-headerless-readable.pdf")
	code, up := postSource(t, hs, key, []upload{{"costs.pdf", "application/pdf", pdf}})
	failed := code != 201
	if !failed {
		client := mcpClient(t, hs, map[string]string{"X-API-Key": key})
		sourceID, _ := up["source_id"].(string)
		extracted, _ := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": sourceID})
		failed = extracted.IsError
		if !failed {
			t.Errorf("the extraction was served: %s", text(extracted))
		}
	}
	for _, c := range raw.Calls() {
		if s := stringMustJSON(c); strings.Contains(s, "Bellweather") || strings.Contains(s, "Ostrander") || strings.Contains(s, "Corwen") {
			t.Errorf("a provider call carried an unaligned party: %s", s)
		}
	}
	if len(raw.Calls()) != 0 {
		t.Errorf("provider calls before the refusal: %d", len(raw.Calls()))
	}
}

// The frozen v1 headerless PDF overprints its Process and Supplier columns, so
// the real OCR reads page 2 with one cell fewer than page 1. The continuation
// cannot be aligned: the upload must be refused, never sent on NER alone.
func TestRealFrozenOverprintedHeaderlessPDFIsRefusedNotSentOnNEROnly(t *testing.T) {
	pdf := leakFixture(t, "document-input-v1", "continuation-headerless.pdf")
	provider, channels, ocrText, refused := realPDFSourceOrRefusal(t, pdf)
	if !refused {
		if l := fragmentLeaks(channels, provider, "Bellweather", "Ostrander", "Oakhurst", "Lindgren", "Cordelia", "Featherstone", "Montague", "Pennywhistle"); len(l) > 0 {
			t.Errorf("served with leaks (OCR text was %q): %v", ocrText, l)
		}
		t.Logf("served without a leak; OCR text %q", ocrText)
		return
	}
	for _, p := range provider {
		if strings.Contains(p, "Bellweather") || strings.Contains(p, "Oakhurst") {
			t.Errorf("a provider call carried a party: %s", p)
		}
	}
}

// realPDFSourceOrRefusal is realPDFSource that reports a refusal (a failed
// upload or a failed tool call) instead of failing the test.
func realPDFSourceOrRefusal(t *testing.T, pdf []byte) (provider []string, channels map[string]string, ocrText string, refused bool) {
	t.Helper()
	for _, bin := range []string{"tesseract", "pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not installed here", bin)
		}
	}
	ocr, err := media.NewOCR(media.Config{TempDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	probe, err := ocr.Prepare(context.Background(), []media.Input{{Info: mustCheck(t, pdf), Data: pdf}})
	if err != nil {
		t.Fatal(err)
	}
	hs, raw, keys := sourceFilesHarness(t, ocr)
	key := issueSourceKey(t, keys, "owner")
	code, up := postSource(t, hs, key, []upload{{"costs.pdf", "application/pdf", pdf}})
	collect := func() {
		for _, c := range raw.Calls() {
			provider = append(provider, stringMustJSON(c))
		}
	}
	if code != 201 {
		collect()
		return provider, nil, probe.Text, true
	}
	client := mcpClient(t, hs, map[string]string{"X-API-Key": key})
	sourceID, _ := up["source_id"].(string)
	extracted, draft := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": sourceID})
	if extracted.IsError {
		collect()
		return provider, nil, probe.Text, true
	}
	predicted, out := callTool(t, client, "predict_origin", map[string]any{"source_id": sourceID, "date": "2026-11-28"})
	collect()
	channels = map[string]string{"extract text": text(extracted), "extract structured": stringMustJSON(draft), "predict text": text(predicted), "predict structured": stringMustJSON(out)}
	return provider, channels, probe.Text, false
}

// The frozen v1.1 headerless "readable" file: real OCR merges Supplier, Contact
// and Country into one printed column on both pages. Either the whole merged
// column is protected or the upload is refused before any provider call.
func TestRealFrozenReadableHeaderlessPDFIsProtectedOrRefusedBeforeTheWire(t *testing.T) {
	pdf := leakFixture(t, "document-input-v1.1", "continuation-headerless-readable.pdf")
	provider, channels, ocrText, refused := realPDFSourceOrRefusal(t, pdf)
	canaries := []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren", "Cordelia", "Featherstone", "Montague", "Pennywhistle", "Bellweather Ostrander", "Oakhurst Lindgren"}
	if refused {
		if len(provider) != 0 {
			t.Errorf("a refused upload reached the provider %d times", len(provider))
		}
		t.Logf("refused before the wire; OCR text %q", ocrText)
		return
	}
	if l := fragmentLeaks(channels, provider, canaries...); len(l) > 0 {
		t.Errorf("served with leaks (OCR text %q): %v", ocrText, l)
	}
	t.Logf("served; OCR text %q", ocrText)
}

func TestMergedMixedPartyHeaderCSVUploadNeverReachesProviderOrMCP(t *testing.T) {
	csv := "Axle costs\nPart,Process,Supplier Contact Country\nRear Axle,Casting,Bellweather Ostrander Oakhurst Lindgren Norway\nBrake Disc,Machining,Bellweather Ostrander Oakhurst Lindgren Greece\n"
	hs, raw, keys := sourceFilesHarness(t, nil)
	key := issueSourceKey(t, keys, "owner")
	code, up := postSource(t, hs, key, []upload{{"merged.csv", "text/csv", []byte(csv)}})
	if code != 201 {
		t.Fatalf("upload %d %v", code, up)
	}
	client := mcpClient(t, hs, map[string]string{"X-API-Key": key})
	sourceID, _ := up["source_id"].(string)
	extracted, draft := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": sourceID})
	predicted, out := callTool(t, client, "predict_origin", map[string]any{"source_id": sourceID, "date": "2026-11-28"})
	var provider []string
	for _, c := range raw.Calls() {
		provider = append(provider, stringMustJSON(c))
	}
	channels := map[string]string{"extract text": text(extracted), "extract structured": stringMustJSON(draft), "predict text": text(predicted), "predict structured": stringMustJSON(out)}
	if l := fragmentLeaks(channels, provider, "Bellweather", "Ostrander", "Oakhurst", "Lindgren"); len(l) > 0 {
		t.Errorf("leaks: %v", l)
	}
}

// The frozen v1 repeated-header PDF prints "Painting by Ludovic Hartwell" from
// the Process column across the Supplier column, and real OCR fuses the
// surname with the supplier's first word. The page is still read as a typed
// table: the run that crosses the boundary is one party value and is tokenized
// whole (its row loses the process "Painting"), every other country and
// process under the repeated header is read, the draft carries the column
// caution, and no part of the name reaches a provider or any other channel.
func TestRealFrozenOverprintedRepeatedHeaderPDFIsReadTypedWithTheCrossingCellTokenized(t *testing.T) {
	pdf := leakFixture(t, "document-input-v1", "continuation-repeated.pdf")
	provider, channels, ocrText, refused := realPDFSourceOrRefusal(t, pdf)
	if refused {
		t.Fatalf("the upload was refused; OCR text %q", ocrText)
	}
	if l := fragmentLeaks(channels, provider, "Kestrelmoor", "Ainsworth", "Pryce", "Ludovic", "Hartwell", "Hartwel", "Holdings"); len(l) > 0 {
		t.Errorf("leaks (OCR text %q): %v", ocrText, l)
	}
	if len(provider) == 0 {
		t.Fatal("no provider call: the case did not reach prediction")
	}
	sent := strings.Join(provider, "\n")
	for _, w := range []string{"Portugal", "Chile", "Peru", "Czechia", "Stamping", "Welding", "Assembly", "Bracket Arm", "Hub Cap"} {
		if !strings.Contains(sent, w) {
			t.Errorf("the typed row value %q did not reach the provider", w)
		}
	}
	if strings.Contains(sent, "Painting") {
		t.Errorf("the crossing cell's process was sent: it is tokenized with the party run")
	}
	if !strings.Contains(channels["extract structured"], "could not be read as separate columns") {
		t.Errorf("the draft does not carry the column caution: %s", channels["extract structured"])
	}
}
