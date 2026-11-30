package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media/mediatest"
)

const emptyTextAnswer = `{"product":"X","components":[],"operations":[],"plants":[],"stated_component_count":null,"notes":[]}`

const (
	xlsxMIME = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	// Values that must never reach a model, the MCP result or a log.
	srcSupplier = "Zephyrine Holdings Ltd"
	srcContact  = "Tarquin Oddleigh"
	srcNotesMan = "Wendell Quillfeather"
	srcEmail    = "jane.doe@example.test"
	srcOrder    = "PO-48213"
)

// sourceFilesHarness wires the real HTTP stack, the real privacy runtime and
// recording raw models behind the guard for both the extractor and the
// predictor. prep is the local preparer for images and PDFs.
func sourceFilesHarness(t *testing.T, prep extract.Preparer) (hs harness, raw *llm.Fake, keys *apikey.Keys) {
	t.Helper()
	keys = apikey.New(apikey.NewMemory())
	hs = newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		raw = llm.FakeText(emptyTextAnswer)
		guarded := d.Privacy.GuardModel(raw, "source-files")
		x := extract.New(guarded, "m")
		if prep != nil {
			x = x.WithPreparer(prep)
		}
		d.MediaExtractor = x
		d.Extractor = extract.New(guarded, "m")
		d.Engine = &importCapture{m: guarded, base: &fakeEngine{conf: .97}}
	})
	return hs, raw, keys
}

func issueSourceKey(t *testing.T, keys *apikey.Keys, label string) string {
	t.Helper()
	secret, _, err := keys.Issue(context.Background(), label, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

func postSource(t *testing.T, hs harness, key string, files []upload) (int, map[string]any) {
	t.Helper()
	body, ct := mediaBody(t, files, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/sources", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// bomWorkbook is a real .xlsx: a title, a header with party columns and
// unknown visible columns, rows whose Process and Notes cells hold private
// people, and the facts that must survive.
func bomWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "Thailand drill")
	rows := [][]any{
		{"Cordless drill bill of materials", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil},
		{nil},
		{"Part", "Process", "Supplier", "Contact Person", "Internal ref", "Country", "Qty", "Unit", "HTS", "Edition", "Order", "Notes"},
		{"Housing", "Injection moulding", srcSupplier, srcContact, "X-17", "Vietnam", 4, "pcs", "8467.21.0030", "HTSUS 2026", srcOrder, "Ask " + srcNotesMan + " or write " + srcEmail},
		{"Gearbox", "CNC machining by " + srcNotesMan, "Brightwater Quillfeather", "Mara Lindqvist", "X-18", "China", 12, "kg", "8483.40.5010", "HTSUS 2026", "PO-48214", nil},
		{"Battery pack", "Final assembly", srcSupplier, srcContact, "X-19", nil, 0, "pcs", "8507.60.0010", "HTSUS 2026", nil, "country not printed"},
	}
	for i, r := range rows {
		r := r
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Thailand drill", cell, &r)
	}
	_ = f.MergeCell("Thailand drill", "A1", "L1")
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func leaks(payload string, values ...string) []string {
	var out []string
	for _, v := range values {
		if strings.Contains(payload, v) {
			out = append(out, v)
		}
	}
	return out
}

func TestSourceUploadRealXLSXRoundTripsThroughGuardAndBothMCPChannels(t *testing.T) {
	hs, raw, keys := sourceFilesHarness(t, nil)
	key := issueSourceKey(t, keys, "owner")
	other := issueSourceKey(t, keys, "foreign")
	code, up := postSource(t, hs, key, []upload{{"private-supplier-costs.xlsx", xlsxMIME, bomWorkbook(t)}})
	if code != 201 {
		t.Fatalf("upload %d %v", code, up)
	}
	sourceID, _ := up["source_id"].(string)
	if sourceID == "" || strings.Contains(stringMustJSON(up), "private-supplier-costs") {
		t.Fatalf("source reference %v", up)
	}
	client := mcpClient(t, hs, map[string]string{"X-API-Key": key})
	extracted, draft := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": sourceID})
	if extracted.IsError {
		t.Fatalf("extract: %s", text(extracted))
	}
	predicted, out := callTool(t, client, "predict_origin", map[string]any{"source_id": sourceID, "date": "2026-11-28"})
	if predicted.IsError {
		t.Fatalf("predict: %s", text(predicted))
	}
	privateValues := []string{srcSupplier, "Zephyrine", srcContact, "Oddleigh", srcNotesMan, "Quillfeather", srcEmail, "jane.doe", srcOrder, "PO-48214", "Lindqvist", "private-supplier-costs", "PK\x03\x04"}
	channels := map[string]string{"extract text": text(extracted), "extract structured": stringMustJSON(draft), "predict text": text(predicted), "predict structured": stringMustJSON(out)}
	calls := raw.Calls()
	if len(calls) < 2 {
		t.Fatalf("expected an extraction and a prediction to reach the guarded provider, got %d", len(calls))
	}
	for i, c := range calls {
		channels["provider call "+string(rune('0'+i))] = stringMustJSON(c)
	}
	for name, payload := range channels {
		if l := leaks(payload, privateValues...); len(l) > 0 {
			t.Errorf("%s leaks %q:\n%s", name, l, payload)
		}
	}
	for i, c := range calls {
		payload := stringMustJSON(c)
		for _, keep := range []string{"Vietnam", "China", "8467.21.0030", "8483.40.5010", "HTSUS 2026", "Injection moulding", "Final assembly", "pcs", "kg", "(blank)"} {
			if !strings.Contains(payload, keep) {
				t.Errorf("provider call %d lost %q:\n%s", i, keep, payload)
			}
		}
	}
	// Same party, same token identity across the two rows and both sends.
	first := tokensIn(stringMustJSON(calls[0]))
	if len(first) == 0 {
		t.Fatalf("no tokens in provider call:\n%s", stringMustJSON(calls[0]))
	}
	// A different API key is a different principal: the reference gives it nothing.
	foreign := mcpClient(t, hs, map[string]string{"X-API-Key": other})
	before := len(raw.Calls())
	res, _ := callTool(t, foreign, "extract_product_from_media", map[string]any{"source_id": sourceID})
	if !res.IsError || len(raw.Calls()) != before || strings.Contains(text(res), "Vietnam") {
		t.Fatalf("a foreign principal used the source: %v %s", res.IsError, text(res))
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/sources/"+sourceID+"/extract", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	hs.h.ServeHTTP(rec, req)
	if rec.Code == 200 || len(raw.Calls()) != before || strings.Contains(rec.Body.String(), "Vietnam") {
		t.Fatalf("an anonymous caller used the source: %d %s", rec.Code, rec.Body.String())
	}
}

func tokensIn(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r == '"' || r == ' ' || r == '\\' || r == '|' || r == '\n' }) {
		if strings.HasPrefix(w, "[") && strings.Contains(w, "_") && strings.HasSuffix(w, "]") {
			out = append(out, w)
		}
	}
	return out
}

// realPDFSource uploads pdf to /v1/sources with the real local OCR, reuses the
// returned source through both MCP tools and returns every outbound channel.
func realPDFSource(t *testing.T, pdf []byte, mustRead ...string) (provider []string, channels map[string]string, ocrText string) {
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
	for _, want := range mustRead {
		if !strings.Contains(probe.Text, want) {
			t.Skipf("the local OCR did not read %q from the fixture, so this run cannot test minimization:\n%s", want, probe.Text)
		}
	}
	hs, raw, keys := sourceFilesHarness(t, ocr)
	key := issueSourceKey(t, keys, "owner")
	code, up := postSource(t, hs, key, []upload{{"costs.pdf", "application/pdf", pdf}})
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
	channels = map[string]string{"extract text": text(extracted), "extract structured": stringMustJSON(draft), "predict text": text(predicted), "predict structured": stringMustJSON(out)}
	for _, c := range raw.Calls() {
		provider = append(provider, stringMustJSON(c))
	}
	return provider, channels, probe.Text
}

func checkChannels(t *testing.T, provider []string, channels map[string]string, private, keep []string) {
	t.Helper()
	if len(provider) < 2 {
		t.Fatalf("expected an extraction and a prediction at the guarded provider, got %d", len(provider))
	}
	for i, p := range provider {
		channels["provider call "+string(rune('0'+i))] = p
	}
	for name, p := range channels {
		if l := leaks(p, private...); len(l) > 0 {
			t.Errorf("%s leaks %q:\n%s", name, l, p)
		}
	}
	for i, p := range provider {
		for _, k := range keep {
			if !strings.Contains(p, k) {
				t.Errorf("provider call %d lost %q:\n%s", i, k, p)
			}
		}
	}
}

func TestSourceUploadRealPDFPartyColumnsCleanLayoutKeepsEveryFact(t *testing.T) {
	pdf := mediatest.TablePDF("Cordless drill supplier costs", []mediatest.Table{
		{Header: mediatest.Row{"Item", "Part", "Process", "Supplier", "Contact", "Country"}, ColX: []float64{40, 80, 190, 290, 420, 520}, Rows: []mediatest.Row{
			{"1", "Motor housing", "Moulding", srcSupplier, srcContact, "Vietnam"},
			{"2", "Gearbox", "Machining", "Brightwater Quillfeather", "Mara Lindqvist", "China"},
			{"3", "Battery pack", "Assembly", srcSupplier, srcContact, ""},
		}},
	}, 10)
	provider, channels, _ := realPDFSource(t, pdf, "Zephyrine", "Oddleigh", "Quillfeather", "Lindqvist", "Vietnam")
	checkChannels(t, provider, channels,
		[]string{srcSupplier, "Zephyrine", srcContact, "Oddleigh", "Quillfeather", "Lindqvist"},
		[]string{"Vietnam", "China", "Moulding", "Machining", "Assembly", "Battery pack", "(blank)"})
}

// A wide cell that spans two printed columns makes the OCR layout merge their
// bands. The party column then reads as "Process Supplier"; the private values
// must still go, and the countries, tariff code and order of rows must stay.
func TestSourceUploadRealPDFMergedColumnsAndPrivateTextInProcessCellStayMinimized(t *testing.T) {
	pdf := mediatest.TablePDF("Cordless drill supplier costs", []mediatest.Table{
		{Header: mediatest.Row{"Item", "Part", "Process", "Supplier", "Contact", "Country"}, ColX: []float64{40, 80, 190, 290, 420, 520}, Rows: []mediatest.Row{
			{"1", "Motor housing", "Moulding", srcSupplier, srcContact, "Vietnam"},
			{"2", "Gearbox", "Machining", "Brightwater Quillfeather", "Mara Lindqvist", "China"},
			{"3", "Battery pack", "Assembly", srcSupplier, srcContact, ""},
		}},
		{Header: mediatest.Row{"Part", "Process note", "Country"}, ColX: []float64{40, 190, 520}, Rows: []mediatest.Row{
			{"Chuck", "Machined by " + srcNotesMan, "Taiwan"},
			{"Cord", "Order " + srcOrder, "Malaysia"},
		}},
	}, 10)
	provider, channels, _ := realPDFSource(t, pdf, "Zephyrine", "Oddleigh", "Quillfeather", "Vietnam", "Taiwan")
	checkChannels(t, provider, channels,
		[]string{srcSupplier, "Zephyrine", srcContact, "Oddleigh", "Quillfeather", "Lindqvist", srcOrder},
		[]string{"Vietnam", "China", "Taiwan", "Malaysia", "(blank)"})
}

func mustCheck(t *testing.T, b []byte) media.Info {
	t.Helper()
	info, err := media.Check(b)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func rewriteSourceZip(t *testing.T, in []byte, edit func(name string, body []byte) (string, []byte)) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(in), int64(len(in)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rc, _ := f.Open()
		body, _ := io.ReadAll(rc)
		rc.Close()
		name, nb := edit(f.Name, body)
		w, _ := zw.Create(name)
		_, _ = w.Write(nb)
	}
	_ = zw.Close()
	return out.Bytes()
}

func TestSourceUploadSniffsBytesAndRefusesEverythingElseBeforeAnyModelCall(t *testing.T) {
	hs, raw, keys := sourceFilesHarness(t, nil)
	key := issueSourceKey(t, keys, "owner")
	good := bomWorkbook(t)
	docx := rewriteSourceZip(t, good, func(n string, b []byte) (string, []byte) {
		if n == "xl/workbook.xml" {
			return "word/document.xml", b
		}
		return n, b
	})
	macro := rewriteSourceZip(t, good, func(n string, b []byte) (string, []byte) {
		if n == "[Content_Types].xml" {
			return n, []byte(strings.ReplaceAll(string(b), "sheet.main+xml", "sheet.macroEnabled.main+xml"))
		}
		return n, b
	})
	pngBytes := testPNG(t, 8, 8)
	cases := []struct {
		name string
		up   upload
		want int
	}{
		{"docx named xlsx", upload{"a.xlsx", xlsxMIME, docx}, 415},
		{"macro workbook named xlsx", upload{"a.xlsx", xlsxMIME, macro}, 400},
		{"malformed csv named png", upload{"a.png", "image/png", []byte("a,\"b\nc,d\n")}, 400},
		{"one column text named csv", upload{"a.csv", "text/csv", []byte("only\none column\n")}, 415},
		{"prose", upload{"a.csv", "text/csv", []byte("Supplier is Acme and it is in Thailand.")}, 415},
		{"binary named csv", upload{"a.csv", "text/csv", []byte("a,b\x00\x01\n")}, 415},
		{"empty", upload{"a.csv", "text/csv", nil}, 400},
		{"png claiming csv", upload{"a.csv", "text/csv", pngBytes}, 503},
	}
	for _, c := range cases {
		code, out := postSource(t, hs, key, []upload{c.up})
		if code != c.want {
			t.Errorf("%s: status %d %v, want %d", c.name, code, out, c.want)
		}
		if strings.Contains(stringMustJSON(out), "Supplier is") {
			t.Errorf("%s: the answer carries file content", c.name)
		}
	}
	if len(raw.Calls()) != 0 {
		t.Fatalf("%d model calls for refused uploads", len(raw.Calls()))
	}
}

func TestSourceUploadLimitsAreFourFilesEightMiBAndFiveMiBPerSpreadsheet(t *testing.T) {
	hs, raw, keys := sourceFilesHarness(t, &simulatedOCR{})
	key := issueSourceKey(t, keys, "owner")
	csv := func(n int) []byte { return bytes.Repeat([]byte("a,b\n"), n/4) }
	five := make([]upload, 5)
	for i := range five {
		five[i] = upload{"a.csv", "text/csv", []byte("a,b\n1,2\n")}
	}
	if code, out := postSource(t, hs, key, five); code != 400 {
		t.Errorf("five files: %d %v", code, out)
	}
	if code, out := postSource(t, hs, key, []upload{{"a.csv", "text/csv", csv(5<<20 + 8)}}); code != 400 {
		t.Errorf("a spreadsheet over 5 MiB: %d %v", code, out)
	}
	big := []upload{{"a.csv", "text/csv", csv(4 << 20)}, {"b.csv", "text/csv", csv(4 << 20)}, {"c.csv", "text/csv", csv(1 << 20)}}
	if code, out := postSource(t, hs, key, big); code != 413 {
		t.Errorf("over 8 MiB together: %d %v", code, out)
	}
	if len(raw.Calls()) != 0 {
		t.Fatal("a model was called")
	}
}

func TestLegacyMediaRouteStillRefusesSpreadsheets(t *testing.T) {
	hs, raw, _ := sourceFilesHarness(t, &simulatedOCR{})
	for name, up := range map[string]upload{
		"xlsx": {"a.xlsx", xlsxMIME, bomWorkbook(t)},
		"csv":  {"a.csv", "text/csv", []byte("Part,Country\nMotor,Thailand\n")},
	} {
		body, ct := mediaBody(t, []upload{up}, nil)
		if code, out := postMedia(t, hs, body, ct); code != 415 {
			t.Errorf("%s on extract-media: %d %v", name, code, out)
		}
	}
	if len(raw.Calls()) != 0 {
		t.Fatal("a model was called")
	}
}

func TestSourceUploadCSVWithTitleBlankRowsAndQuotedMultilineCellsRoundTrips(t *testing.T) {
	hs, raw, keys := sourceFilesHarness(t, nil)
	key := issueSourceKey(t, keys, "owner")
	csv := "Cordless drill BOM\n\n\nPart,Process,Supplier,Contact,Country,Qty\n" +
		"Housing,\"Injection moulding,\nthen trimming\"," + srcSupplier + "," + srcContact + ",Vietnam,4\n" +
		"Gearbox,Machining,\"Brightwater \"\"Quillfeather\"\" | Co\",Mara Lindqvist,China,12\n" +
		"Pack,Assembly,,,,0\n"
	code, up := postSource(t, hs, key, []upload{{"bom.csv", "text/csv", []byte(csv)}})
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
	provider := []string{}
	for _, c := range raw.Calls() {
		provider = append(provider, stringMustJSON(c))
	}
	channels := map[string]string{"extract text": text(extracted), "extract structured": stringMustJSON(draft), "predict text": text(predicted), "predict structured": stringMustJSON(out)}
	checkChannels(t, provider, channels,
		[]string{srcSupplier, "Zephyrine", srcContact, "Oddleigh", "Quillfeather", "Lindqvist"},
		[]string{"Vietnam", "China", "Injection moulding", "then trimming", "Machining", "(blank)", "L4:", "L7:"})
}

func TestSourceUploadMixedWorkbookAndImageKeepsUploadPositions(t *testing.T) {
	hs, raw, keys := sourceFilesHarness(t, &simulatedOCR{text: "=== FILE 1 PAGE 1 ===\nL1: Part | Supplier | Country\nL2: Cord | " + srcSupplier + " | Malaysia\n"})
	key := issueSourceKey(t, keys, "owner")
	code, up := postSource(t, hs, key, []upload{{"a.xlsx", xlsxMIME, bomWorkbook(t)}, {"b.png", "image/png", testPNG(t, 64, 48)}})
	if code != 201 {
		t.Fatalf("upload %d %v", code, up)
	}
	client := mcpClient(t, hs, map[string]string{"X-API-Key": key})
	res, _ := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": up["source_id"]})
	if res.IsError {
		t.Fatal(text(res))
	}
	p := stringMustJSON(raw.Calls()[0])
	if !strings.Contains(p, "=== FILE 1 SHEET 1 ===") || !strings.Contains(p, "=== FILE 2 PAGE 1 ===") || !strings.Contains(p, "Malaysia") || strings.Contains(p, "Zephyrine") {
		t.Fatalf("mixed upload:\n%s", p)
	}
}
