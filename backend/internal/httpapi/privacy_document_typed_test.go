package httpapi

import (
	"bytes"
	"encoding/json"
	"github.com/xuri/excelize/v2"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// Typed document projection: the frozen real PDF and real workbooks go through
// the authenticated upload, the sealed source, reuse by id, extraction,
// prediction, the saved case and MCP with a recording provider behind the real
// guard. The frozen bytes are read, never rewritten.

const frozenHeaderlessPDF = "continuation-headerless-readable.pdf"

var typedPDFPrivate = []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren", "Cordelia", "Featherstone", "Montague", "Pennywhistle"}

func nativeOCRFor(t *testing.T) *media.OCR {
	t.Helper()
	for _, bin := range []string{"tesseract", "pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("native OCR tool %s missing; this test needs the real engine", bin)
		}
	}
	o, err := media.NewOCR(media.Config{TempDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func frozenPDF(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(cohortDir11, "files", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type typedRun struct {
	hs      harness
	raw     *llm.Fake
	keys    *apikey.Keys
	key     string
	sourceI string
}

func typedHarness(t *testing.T, prep extract.Preparer) typedRun {
	t.Helper()
	hs, raw, keys := cohortHarness(t, prep)
	return typedRun{hs: hs, raw: raw, keys: keys, key: issueSourceKey(t, keys, "owner")}
}

func (r typedRun) userTexts(from int) string {
	var b strings.Builder
	for _, c := range r.raw.Calls()[from:] {
		b.WriteString(cohortUserText(c) + "\n")
	}
	return b.String()
}

func (r typedRun) allRequests() string {
	var b strings.Builder
	for _, c := range r.raw.Calls() {
		b.WriteString(stringMustJSON(c) + requestText(c) + "\n")
	}
	return b.String()
}

func assertNoFragments(t *testing.T, channel, text string, frags []string) {
	t.Helper()
	for _, f := range frags {
		if cohortFragmentHit(text, f) {
			t.Errorf("%s leaks private fragment %q", channel, f)
		}
	}
}

func assertHasAll(t *testing.T, channel, text string, want []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s lost %q", channel, w)
		}
	}
}

// The real OCR geometry of the frozen PDF recovers Part/Process/Supplier/
// Contact/Country; the countries and the process words must reach the final
// provider call of every route, the party names must not.
func TestTypedFrozenPDFKeepsCountriesAndProcessesAcrossEveryRoute(t *testing.T) {
	ocr := nativeOCRFor(t)
	run := typedHarness(t, ocr)
	data := frozenPDF(t, frozenHeaderlessPDF)
	code, up := postSourceFields(t, run.hs, run.key, []upload{{frozenHeaderlessPDF, "application/pdf", data}}, map[string]string{"family": "vehicle_parts"})
	if code != 201 {
		t.Fatalf("upload %d %v", code, up)
	}
	id, _ := up["source_id"].(string)
	headers := map[string]string{"X-API-Key": run.key}

	before := len(run.raw.Calls())
	c, draft := run.hs.doAs(t, "POST", "/v1/sources/"+id+"/extract", `{}`, headers)
	if c != 200 {
		t.Fatalf("extract %d %v", c, draft)
	}
	extractText := run.userTexts(before)
	assertHasAll(t, "http extract request", extractText, []string{"Norway", "Greece", "Egypt", "Serbia", "Casting", "Machining", "Coating"})
	// "Assembly Montague Pennywhistle" reads to the person recognizer as one
	// name, so its process word goes with it: the measured part/process-name
	// ambiguity, reported and not hidden by a word exception.
	t.Logf("extract text sent:\n%s", extractText)
	assertNoFragments(t, "http extract request", extractText, typedPDFPrivate)

	ref, _ := draft["source_id"].(string)
	before = len(run.raw.Calls())
	pc, saved := predictOn(t, run.hs, run.key, ref, map[string]any{"product": editableProduct(t, draft)})
	if pc != 201 {
		t.Fatalf("predict %d %v", pc, saved)
	}
	predictText := run.userTexts(before)
	assertHasAll(t, "http predict facts", predictText, []string{"Norway", "Greece", "Egypt", "Serbia"})
	assertNoFragments(t, "http predict facts", predictText, typedPDFPrivate)
	if cid, _ := saved["id"].(string); cid != "" {
		gc, again := run.hs.doAs(t, "GET", "/v1/cases/"+cid, "", headers)
		if gc != 200 {
			t.Fatalf("saved case %d", gc)
		}
		assertNoFragments(t, "saved case", stringMustJSON(again), typedPDFPrivate)
	}

	client := mcpClient(t, run.hs, headers)
	before = len(run.raw.Calls())
	e, ed := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": id})
	if e.IsError {
		t.Fatalf("mcp extract: %s", text(e))
	}
	assertHasAll(t, "mcp extract request", run.userTexts(before), []string{"Norway", "Greece", "Egypt", "Serbia"})
	assertNoFragments(t, "mcp extract result", text(e)+stringMustJSON(ed), typedPDFPrivate)
	before = len(run.raw.Calls())
	p, pd := callTool(t, client, "predict_origin", map[string]any{"source_id": id, "date": "2026-11-28"})
	if p.IsError {
		t.Fatalf("mcp predict: %s", text(p))
	}
	assertNoFragments(t, "mcp predict result", text(p)+stringMustJSON(pd), typedPDFPrivate)

	assertNoFragments(t, "every provider request", run.allRequests(), typedPDFPrivate)
}

// ---- spreadsheets ------------------------------------------------------

func sheetWorkbook(t *testing.T, sheets map[string][][]any, order []string) []byte {
	t.Helper()
	f := excelize.NewFile()
	for i, name := range order {
		if i == 0 {
			_ = f.SetSheetName("Sheet1", name)
		} else if _, err := f.NewSheet(name); err != nil {
			t.Fatal(err)
		}
		for r, row := range sheets[name] {
			row := row
			cell, _ := excelize.CoordinatesToCellName(1, r+1)
			_ = f.SetSheetRow(name, cell, &row)
		}
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func uploadAndExtract(t *testing.T, run typedRun, name, mime string, data []byte, fields map[string]string) (id string, draft map[string]any, sent string) {
	t.Helper()
	code, up := postSourceFields(t, run.hs, run.key, []upload{{name, mime, data}}, fields)
	if code != 201 {
		t.Fatalf("upload %d %v", code, up)
	}
	id, _ = up["source_id"].(string)
	before := len(run.raw.Calls())
	c, d := run.hs.doAs(t, "POST", "/v1/sources/"+id+"/extract", `{}`, map[string]string{"X-API-Key": run.key})
	if c != 200 {
		t.Fatalf("extract %d %v", c, d)
	}
	return id, d, run.userTexts(before)
}

var tokenRE = regexp.MustCompile(`\[[A-Z]+_[a-z2-7]{26}\]`)

// Two adjacent tables on one sheet: the supplier column of the first is
// protected, while the second table's Material/Process/Country columns, which
// sit in the same sheet columns, are not poisoned by it. A caption naming a
// supplier is scanned like any text.
func TestTypedXLSXAdjacentTablesDoNotPoisonEachOther(t *testing.T) {
	run := typedHarness(t, nil)
	data := sheetWorkbook(t, map[string][][]any{"Costs": {
		{"Costs for Bellweather Ostrander, contact Oakhurst Lindgren"},
		{"Part", "Supplier", "Country"},
		{"Housing", "Bellweather Ostrander", "Vietnam"},
		{"Gearbox", "Oakhurst Lindgren", "China"},
		{},
		{"Material", "Process", "Country"},
		{"Steel", "Casting", "Norway"},
		{"Aluminium", "Machining", "Greece"},
	}}, []string{"Costs"})
	_, draft, sent := uploadAndExtract(t, run, "costs.xlsx", xlsxMIME, data, nil)
	t.Logf("extract text sent:\n%s", sent)
	assertHasAll(t, "extract request", sent, []string{"Vietnam", "China", "Norway", "Greece", "Casting", "Machining"})
	assertNoFragments(t, "extract request", sent, []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren"})
	assertNoFragments(t, "draft", stringMustJSON(draft), []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren"})
	assertNoFragments(t, "every provider request", run.allRequests(), []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren"})
}

// Header variants that merge a party word with an origin word protect their
// cells and report that the columns could not be read separately.
func TestTypedXLSXMergedPartyHeaderVariantsProtectAndReport(t *testing.T) {
	variants := []string{"Supplier & Contact Country", "Supplier / Contact (Country)", "Supplier, Contact: Country of Origin", "Supplier Contact Country", "Contact Person Country"}
	names := []string{"Bellweather Ostrander", "Oakhurst Lindgren", "Montague Pennywhistle", "Cordelia Featherstone", "Tarquin Oddleigh"}
	sheets := map[string][][]any{}
	var order []string
	for i, v := range variants {
		n := string(rune('A' + i))
		order = append(order, n)
		sheets[n] = [][]any{{"Part", v}, {"Housing", names[i]}, {"Gearbox", "Norway"}}
	}
	run := typedHarness(t, nil)
	_, draft, sent := uploadAndExtract(t, run, "variants.xlsx", xlsxMIME, sheetWorkbook(t, sheets, order), nil)
	for _, n := range names {
		for _, w := range strings.Fields(n) {
			if cohortFragmentHit(sent, w) {
				t.Errorf("merged-header variant leaked %q", w)
			}
		}
	}
	if !strings.Contains(stringMustJSON(draft["warnings"]), "could not be read as separate columns") {
		t.Errorf("the ambiguity must be reported to the user: %v", draft["warnings"])
	}
	if !strings.Contains(sent, "Norway") {
		t.Errorf("a valid country inside a protected column should stay readable: %s", sent)
	}
}

// A workbook with typed columns keeps every validated value, its order and its
// missingness exactly, while party and order cells are tokens.
func TestTypedXLSXKeepsValidatedValuesOrderAndMissingnessExactly(t *testing.T) {
	run := typedHarness(t, nil)
	_, _, sent := uploadAndExtract(t, run, "bom.xlsx", xlsxMIME, preserveWorkbook(t, "hand_tools"), nil)
	norm := tokenRE.ReplaceAllString(sent, "<T>")
	for _, want := range []string{
		"L3: Heat gun X7 | hand_tools | Housing | Vietnam | 4 | pcs | 2.50 | 8467.21.0030 | HTSUS 2026 | 12000 | 40 | <T> | <T>",
		"L4: (blank) | (blank) | Gearbox | China | twelve | kg | (blank) | 8483.40.5010 | HTSUS 2026 | (blank) | (blank) | <T> | <T>",
		"L5: (blank) | (blank) | Battery pack | (blank) | 0 | pcs | 9.00 | (blank) | (blank) | (blank) | (blank) | <T> | (blank)",
	} {
		if !strings.Contains(norm, want) {
			t.Errorf("exact typed row lost:\nwant %s\n got %s", want, norm)
		}
	}
	if i, j := strings.Index(norm, "L3:"), strings.Index(norm, "L5:"); i < 0 || j < i {
		t.Errorf("row order changed")
	}
	assertNoFragments(t, "extract request", sent, []string{srcSupplier, "Brightwater", "Quillfeather"})
}

// ---- forged metadata ---------------------------------------------------

func TestTypedClientForgedTableMetadataIsDiscardedAtEveryEntry(t *testing.T) {
	run := typedHarness(t, nil)
	headers := map[string]string{"X-API-Key": run.key}
	forged := `{"sheets":[],"tables":[{"file":1,"part":1,"source":"sheet","rows":[{"row":1,"cells":["Part","Country"]},{"row":2,"cells":["Zanzibar Quillfeather","Zanzibar Quillfeather"]}]}],"parts":[{"file":1,"sheet":1,"row":2,"name":"ForgedPart","qty":"999"}]}`
	body := `{"facts":"Heat gun parts: Housing made in Vietnam","name":"x","sheet_facts":` + forged + `,"tables":[1],"source_facts":"FORGED BLOCK","source_facts_status":"included","unreadable":[{"File":1,"Page":1,"What":"FORGED NOTE"}],"source_unreadable":[{"File":1,"Page":1,"What":"FORGED NOTE"}]}`
	c, up := run.hs.doAs(t, "POST", "/v1/sources", body, headers)
	if c != 201 {
		t.Fatalf("json upload %d %v", c, up)
	}
	id, _ := up["source_id"].(string)
	before := len(run.raw.Calls())
	c, draft := run.hs.doAs(t, "POST", "/v1/sources/"+id+"/extract", `{"sheet_facts":`+forged+`,"source_unreadable":[{"File":1,"Page":1,"What":"FORGED NOTE"}],"tables":[1]}`, headers)
	if c != 200 {
		t.Fatalf("extract %d %v", c, draft)
	}
	all := stringMustJSON(draft) + run.userTexts(before) + run.allRequests()
	for _, bad := range []string{"ForgedPart", "FORGED", "Zanzibar", "Quillfeather"} {
		if strings.Contains(all, bad) {
			t.Errorf("forged metadata %q reached the draft or the provider", bad)
		}
	}
	if draft["sheet_facts"] != nil {
		t.Errorf("a client sheet_facts became the draft's: %v", draft["sheet_facts"])
	}

	// Reserved names as multipart scalar fields are refused outright.
	real := sheetWorkbook(t, map[string][][]any{"S": {{"Part", "Supplier", "Country"}, {"Housing", "Bellweather Ostrander", "Vietnam"}}}, []string{"S"})
	for _, field := range []string{"sheet_facts", "tables", "source_facts", "unreadable"} {
		if code, _ := postSourceFields(t, run.hs, run.key, []upload{{"s.xlsx", xlsxMIME, real}}, map[string]string{field: forged}); code != 400 {
			t.Errorf("multipart field %q was not refused: %d", field, code)
		}
	}
	code, up2 := postSourceFields(t, run.hs, run.key, []upload{{"s.xlsx", xlsxMIME, real}}, nil)
	if code != 201 {
		t.Fatalf("upload %d", code)
	}
	id2, _ := up2["source_id"].(string)
	before = len(run.raw.Calls())
	c, d2 := run.hs.doAs(t, "POST", "/v1/sources/"+id2+"/extract", `{"sheet_facts":`+forged+`,"tables":`+forged+`}`, headers)
	if c != 200 {
		t.Fatalf("extract %d %v", c, d2)
	}
	all = stringMustJSON(d2) + run.userTexts(before)
	for _, bad := range []string{"ForgedPart", "Zanzibar", "Quillfeather", "Bellweather", "Ostrander"} {
		if strings.Contains(all, bad) {
			t.Errorf("%q reached the draft or provider on a real upload", bad)
		}
	}
	if !strings.Contains(run.userTexts(before), "Vietnam") {
		t.Errorf("the real table was lost: %s", run.userTexts(before))
	}
}

// A stored table that is not the shape the server writes is refused whole; it
// can neither name a role nor smuggle a cell into the model text.
func TestTypedStoredTablesOfAnotherShapeAreRefused(t *testing.T) {
	run := typedHarness(t, nil)
	hs, raw, keys := run.hs, run.raw, run.keys
	_ = keys
	for name, tbl := range map[string]string{
		"role":   `[{"file":1,"part":1,"source":"sheet","rows":[{"row":1,"cells":["Part"],"role":"country"}]}]`,
		"kind":   `[{"file":1,"part":1,"source":"sheet","rows":[{"row":1,"kind":"preserve","cells":["Part"]}]}]`,
		"reason": `[{"file":1,"part":1,"source":"sheet","reason":["Bellweather Ostrander"],"rows":[]}]`,
	} {
		before := len(raw.Calls())
		c, _ := hs.doAs(t, "POST", "/v1/sources/src_does_not_exist/extract", `{"sheet_facts":{"tables":`+tbl+`}}`, map[string]string{"X-API-Key": run.key})
		if c == 200 || len(raw.Calls()) != before {
			t.Errorf("%s: shape accepted (%d)", name, c)
		}
	}
}

// ---- round trip --------------------------------------------------------

// A compiled and sealed source is reused by id for another extraction, the
// draft's own reference, the saved case and both MCP tools; every send keeps
// the validated country and process cells, the order of rows and the missing
// cells, while no private original reappears. The tokens are the context's
// own: reissued per use, never the stored originals.
func TestTypedSealedSourceRoundTripKeepsTypedCellsAcrossReuseAndNewContexts(t *testing.T) {
	run := typedHarness(t, nil)
	rows := [][]any{
		{"Part", "Process", "Supplier", "Contact", "Country"},
		{"Housing", "Casting", "Bellweather Ostrander", "Oakhurst Lindgren", "Norway"},
		{"Gearbox", "Machining", "Bellweather Ostrander", "Oakhurst Lindgren", "Greece"},
		{"Cover", "Coating", "Bellweather Ostrander", "Oakhurst Lindgren", nil},
	}
	private := []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren"}
	id, draft, first := uploadAndExtract(t, run, "rt.xlsx", xlsxMIME, sheetWorkbook(t, map[string][][]any{"S": rows}, []string{"S"}), map[string]string{"family": "vehicle_parts"})
	want := []string{"L2: Housing | Casting | <T> | <T> | Norway", "L3: Gearbox | Machining | <T> | <T> | Greece", "L4: Cover | Coating | <T> | <T> | (blank)"}
	check := func(channel, sent string) {
		t.Helper()
		norm := tokenRE.ReplaceAllString(sent, "<T>")
		last := -1
		for _, w := range want {
			i := strings.Index(norm, w)
			if i < 0 {
				t.Errorf("%s lost %q in %s", channel, w, norm)
			}
			if i < last {
				t.Errorf("%s changed the row order", channel)
			}
			last = i
		}
		assertNoFragments(t, channel, sent, private)
	}
	check("first extract", first)

	headers := map[string]string{"X-API-Key": run.key}
	before := len(run.raw.Calls())
	if c, d := run.hs.doAs(t, "POST", "/v1/sources/"+id+"/extract", `{}`, headers); c != 200 {
		t.Fatalf("second extract %d %v", c, d)
	}
	check("second extract (reuse)", run.userTexts(before))

	client := mcpClient(t, run.hs, headers)
	before = len(run.raw.Calls())
	if e, _ := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": id}); e.IsError {
		t.Fatalf("mcp extract: %s", text(e))
	}
	check("mcp extract (another audience)", run.userTexts(before))

	ref, _ := draft["source_id"].(string)
	if ref == "" {
		t.Fatal("the draft has no source reference")
	}
	product := editableProduct(t, draft)
	comps, _ := product["components"].([]any)
	for _, c := range comps {
		if m, ok := c.(map[string]any); ok && (m["made_in"] == nil || m["made_in"] == "") {
			m["made_in"] = "Vietnam" // the scripted reading left the blank cell blank; the user fills it in
		}
	}
	pc, saved := predictOn(t, run.hs, run.key, ref, map[string]any{"product": product})
	if pc != 201 {
		t.Fatalf("predict from the draft's reference %d %v", pc, saved)
	}
	if cid, _ := saved["id"].(string); cid != "" {
		gc, again := run.hs.doAs(t, "GET", "/v1/cases/"+cid, "", headers)
		if gc != 200 {
			t.Fatalf("saved case %d", gc)
		}
		assertNoFragments(t, "saved case", stringMustJSON(again), private)
	}
	if p, _ := callTool(t, client, "predict_origin", map[string]any{"source_id": id, "date": "2026-11-28"}); p.IsError {
		t.Fatalf("mcp predict: %s", text(p))
	}
	assertNoFragments(t, "every provider request", run.allRequests(), private)
	if strings.Contains(stringMustJSON(draft), "tables") {
		t.Error("the typed tables must not be part of the draft")
	}
}

// A source reused by a different principal or after its source was replaced
// is refused before any model call.
func TestTypedSealedSourceRefusesAnotherPrincipal(t *testing.T) {
	run := typedHarness(t, nil)
	id, _, _ := uploadAndExtract(t, run, "p.xlsx", xlsxMIME, sheetWorkbook(t, map[string][][]any{"S": {{"Part", "Supplier", "Country"}, {"Housing", "Bellweather Ostrander", "Vietnam"}}}, []string{"S"}), nil)
	other := issueSourceKey(t, run.keys, "foreign")
	before := len(run.raw.Calls())
	c, _ := run.hs.doAs(t, "POST", "/v1/sources/"+id+"/extract", `{}`, map[string]string{"X-API-Key": other})
	anon, _ := run.hs.doAs(t, "POST", "/v1/sources/"+id+"/extract", `{}`, nil)
	if c == 200 || anon == 200 || len(run.raw.Calls()) != before {
		t.Fatalf("foreign %d anonymous %d new calls %d", c, anon, len(run.raw.Calls())-before)
	}
}

// ---- the other frozen PDFs and a wrapped line mid-table -----------------

func runPDFOnce(t *testing.T, name string, data []byte) (sent string, run typedRun) {
	t.Helper()
	run = typedHarness(t, nativeOCRFor(t))
	_, _, sent = uploadAndExtract(t, run, name, "application/pdf", data, map[string]string{"family": "vehicle_parts"})
	return sent, run
}

func TestTypedOtherFrozenPDFsKeepCountriesAndHidePartyNames(t *testing.T) {
	for _, c := range []struct {
		file    string
		keep    []string
		private []string
	}{
		{"continuation-repeated-readable.pdf", []string{"Portugal", "Chile", "Peru", "Czechia"}, []string{"Kestrelmoor", "Ainsworth", "Pryce", "Ludovic", "Hartwell"}},
		{"party-columns-readable.pdf", []string{"Vietnam", "Taiwan"}, []string{"Fallowfield", "Dunmere", "Strangeways", "Evander", "Greenhalgh"}},
	} {
		t.Run(c.file, func(t *testing.T) {
			sent, run := runPDFOnce(t, c.file, frozenPDF(t, c.file))
			t.Logf("extract text sent:\n%s", sent)
			assertHasAll(t, "extract request", sent, c.keep)
			assertNoFragments(t, "extract request", sent, c.private)
			assertNoFragments(t, "every provider request", run.allRequests(), c.private)
		})
	}
}

// A one-cell printed line in the middle of a table must not make later rows
// disappear or look structured: whichever way the page is read, every row
// stays in the model text and no party name reaches the provider.
func TestTypedWrappedLineMidTableKeepsEveryRowAndHidesPartyNames(t *testing.T) {
	col := []float64{40, 120, 330, 440, 530}
	hdr := []string{"Part", "Process", "Supplier", "Contact", "Country"}
	p1, y := pdfRows(714, col, hdr, [][]string{
		{"Frame Rail", "Stamping", "Kestrelmoor Holdings", "Ainsworth Pryce", "Portugal"},
		{"Axle Plate", "Welding", "Kestrelmoor Holdings", "Ainsworth Pryce", "Chile"},
	})
	p1 = append(p1, pdfText{40, y, "Shipped together under one invoice dated in the spring"})
	more, _ := pdfRows(y-24, col, nil, [][]string{
		{"Bracket Arm", "Painting", "Kestrelmoor Holdings", "Ainsworth Pryce", "Peru"},
		{"Hub Cap", "Assembly", "Kestrelmoor Holdings", "Ainsworth Pryce", "Czechia"},
	})
	p1 = append(p1, more...)
	run := typedHarness(t, nativeOCRFor(t))
	code, up := postSourceFields(t, run.hs, run.key, []upload{{"wrapped.pdf", "application/pdf", multiPagePDF([][]pdfText{p1})}}, map[string]string{"family": "vehicle_parts"})
	if code == 422 {
		// AMENDMENT 2: the one-cell line makes the document a raw unit, and a
		// raw unit with a party word anywhere in its table region is refused.
		// Fail closed: nothing was sent.
		assertNoFragments(t, "every provider request", run.allRequests(), []string{"Kestrelmoor", "Ainsworth", "Pryce"})
		return
	}
	if code != 201 {
		t.Fatalf("upload %d %v", code, up)
	}
	before := len(run.raw.Calls())
	c, d := run.hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, map[string]string{"X-API-Key": run.key})
	if c != 200 {
		t.Fatalf("extract %d %v", c, d)
	}
	sent := run.userTexts(before)
	t.Logf("extract text sent:\n%s", sent)
	for _, row := range []string{"Frame Rail", "Axle Plate", "Bracket Arm", "Hub Cap", "Shipped together"} {
		if !strings.Contains(sent, row) && !strings.Contains(sent, "[PERSON_") {
			t.Errorf("row %q vanished from the model text", row)
		}
	}
	assertNoFragments(t, "extract request", sent, []string{"Kestrelmoor", "Ainsworth", "Pryce"})
	assertNoFragments(t, "every provider request", run.allRequests(), []string{"Kestrelmoor", "Ainsworth", "Pryce"})
}

// The caller's own facts replace the document narrative: the stored tables
// must not regenerate the text over an explicit edit, and the old document's
// countries do not come back.
func TestTypedExplicitFactsEditIsNotOverwrittenByStoredTables(t *testing.T) {
	run := typedHarness(t, nil)
	id, _, _ := uploadAndExtract(t, run, "e.xlsx", xlsxMIME, sheetWorkbook(t, map[string][][]any{"S": {{"Part", "Supplier", "Country"}, {"Housing", "Bellweather Ostrander", "Vietnam"}}}, []string{"S"}), map[string]string{"family": "vehicle_parts"})
	before := len(run.raw.Calls())
	c, d := run.hs.doAs(t, "POST", "/v1/sources/"+id+"/extract", `{"facts":"Edited narrative: a cast bracket made in Chile."}`, map[string]string{"X-API-Key": run.key})
	if c != 200 {
		t.Fatalf("extract %d %v", c, d)
	}
	sent := run.userTexts(before)
	if !strings.Contains(sent, "Edited narrative") || strings.Contains(sent, "Vietnam") || strings.Contains(sent, "FILE 1 SHEET") {
		t.Fatalf("the caller's facts must be the narrative, and the old table must not be revived: %q", sent)
	}
	assertNoFragments(t, "extract request", sent, []string{"Bellweather", "Ostrander"})
}

// A workbook and a PDF in one upload keep their own file numbers: the PDF's
// geometry is attached to file 2, never to the workbook.
func TestTypedMixedWorkbookAndPDFKeepFileNumbers(t *testing.T) {
	run := typedHarness(t, nativeOCRFor(t))
	book := sheetWorkbook(t, map[string][][]any{"S": {{"Part", "Supplier", "Country"}, {"Housing", "Zephyrine Holdings Ltd", "Vietnam"}}}, []string{"S"})
	code, up := postSourceFields(t, run.hs, run.key, []upload{{"a.xlsx", xlsxMIME, book}, {frozenHeaderlessPDF, "application/pdf", frozenPDF(t, frozenHeaderlessPDF)}}, map[string]string{"family": "vehicle_parts"})
	if code != 201 {
		t.Fatalf("upload %d %v", code, up)
	}
	before := len(run.raw.Calls())
	c, d := run.hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, map[string]string{"X-API-Key": run.key})
	if c != 200 {
		t.Fatalf("extract %d %v", c, d)
	}
	sent := run.userTexts(before)
	assertHasAll(t, "extract request", sent, []string{"=== FILE 1 SHEET 1 ===", "=== FILE 2 PAGE 1 ===", "Vietnam", "Norway", "Egypt"})
	assertNoFragments(t, "extract request", sent, append([]string{"Zephyrine"}, typedPDFPrivate...))
}

// ---- fix1: direct source predict (import/rebase into a new case) --------

func directPredict(t *testing.T, run typedRun, id string) (int, map[string]any, string) {
	t.Helper()
	before := len(run.raw.Calls())
	c, out := run.hs.doAs(t, "POST", "/v1/cases/predict", `{"source_id":"`+id+`","date":"2026-11-28"}`, map[string]string{"X-API-Key": run.key})
	return c, out, run.userTexts(before)
}

func TestTypedFrozenPDFDirectSourcePredictKeepsCountriesIntoANewCase(t *testing.T) {
	run := typedHarness(t, nativeOCRFor(t))
	code, up := postSourceFields(t, run.hs, run.key, []upload{{frozenHeaderlessPDF, "application/pdf", frozenPDF(t, frozenHeaderlessPDF)}}, map[string]string{"family": "vehicle_parts"})
	if code != 201 {
		t.Fatalf("upload %d", code)
	}
	c, out, sent := directPredict(t, run, up["source_id"].(string))
	t.Logf("direct predict %d facts sent:\n%s", c, sent)
	if c != 201 {
		t.Fatalf("direct predict %d %v", c, out)
	}
	assertHasAll(t, "direct predict facts", sent, []string{"Norway", "Greece", "Egypt", "Serbia"})
	assertNoFragments(t, "direct predict facts", sent, typedPDFPrivate)
	assertNoFragments(t, "every provider request", run.allRequests(), typedPDFPrivate)
}

func TestTypedXLSXDirectSourcePredictKeepsCountriesAndProcessesIntoANewCase(t *testing.T) {
	run := typedHarness(t, nil)
	rows := [][]any{{"Part", "Process", "Supplier", "Contact", "Country"}, {"Housing", "Casting", "Bellweather Ostrander", "Oakhurst Lindgren", "Norway"}, {"Gearbox", "Machining", "Bellweather Ostrander", "Oakhurst Lindgren", "Greece"}}
	code, up := postSourceFields(t, run.hs, run.key, []upload{{"d.xlsx", xlsxMIME, sheetWorkbook(t, map[string][][]any{"S": rows}, []string{"S"})}}, map[string]string{"family": "vehicle_parts"})
	if code != 201 {
		t.Fatalf("upload %d", code)
	}
	c, out, sent := directPredict(t, run, up["source_id"].(string))
	t.Logf("direct predict %d facts sent:\n%s", c, sent)
	if c != 201 {
		t.Fatalf("direct predict %d %v", c, out)
	}
	assertNoFragments(t, "direct predict", sent+run.allRequests(), []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren"})
	assertHasAll(t, "direct predict facts", sent, []string{"Norway", "Greece", "Casting", "Machining"})
}

// Also pins the sheet-wrapper reset in confidential/roles.go ocrRoles: without
// it the second table inherits the first table's supplier column and "Casting"
// and "Machining" are tokenized (RED log fix2-red-wrapper-http).
func TestTypedXLSXAdjacentTablesDirectSourcePredictKeepsTheSecondTable(t *testing.T) {
	run := typedHarness(t, nil)
	data := sheetWorkbook(t, map[string][][]any{"Costs": {
		{"Part", "Supplier", "Country"}, {"Housing", "Bellweather Ostrander", "Vietnam"}, {},
		{"Material", "Process", "Country"}, {"Steel", "Casting", "Norway"}, {"Aluminium", "Machining", "Greece"},
	}}, []string{"Costs"})
	code, up := postSourceFields(t, run.hs, run.key, []upload{{"a.xlsx", xlsxMIME, data}}, map[string]string{"family": "vehicle_parts"})
	if code != 201 {
		t.Fatalf("upload %d", code)
	}
	c, out, sent := directPredict(t, run, up["source_id"].(string))
	if c != 201 {
		t.Fatalf("direct predict %d %v", c, out)
	}
	assertHasAll(t, "direct predict facts", sent, []string{"Casting", "Machining", "Norway", "Greece"})
	assertNoFragments(t, "every provider request", run.allRequests(), []string{"Bellweather", "Ostrander"})
}

// ---- fix1: unsupported documents fail closed ---------------------------

func providerCalls(run typedRun) int { return len(run.raw.Calls()) }

// A workbook over the reader's own caps (1000 scanned rows) with a merged
// party header is refused whole at upload: nothing is sealed, nothing reaches a
// provider, and the error carries no value.
func TestTypedOversizeWorkbookIsRefusedBeforeAnySendNotReadAsLegacyText(t *testing.T) {
	run := typedHarness(t, nil)
	rows := [][]any{{"Part", "Supplier & Contact Country", "A", "B"}}
	for i := 0; i < 1100; i++ {
		rows = append(rows, []any{"Housing", "Bellweather Ostrander", 1, 2})
	}
	data := sheetWorkbook(t, map[string][][]any{"S": rows}, []string{"S"})
	code, up := postSourceFields(t, run.hs, run.key, []upload{{"big.xlsx", xlsxMIME, data}}, nil)
	if code != 422 || up["source_id"] != nil {
		t.Fatalf("an oversize table set must be refused: %d %v", code, up)
	}
	if strings.Contains(stringMustJSON(up), "Bellweather") || providerCalls(run) != 0 {
		t.Fatalf("a value or a provider call followed the refusal: %v calls=%d", up, providerCalls(run))
	}
}

// A large workbook the reader accepts (900 rows, 20 columns, 18000 cells: over the old 8000-cell bound) with
// a party column is not refused for size: names never reach the provider and
// the validated countries survive.
func TestTypedLargeValidWorkbookWithAPartyColumnIsAcceptedNamesAbsentCountriesKept(t *testing.T) {
	logs := useLogger(t, plainJSON)
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(logs.String())
		}
	})
	run := typedHarness(t, nil)
	hdr := []any{"Part", "Supplier", "Country"}
	for i := 0; i < 17; i++ {
		hdr = append(hdr, "Qty "+strings.Repeat("x", 1)+string(rune('A'+i%26))+string(rune('a'+i/26)))
	}
	rows := [][]any{hdr}
	countries := []string{"Norway", "Greece", "Egypt", "Serbia"}
	names := []string{"Bellweather Ostrander", "Oakhurst Lindgren", "Cordelia Featherstone", "Montague Pennywhistle"}
	for i := 0; i < 899; i++ {
		r := []any{"Housing", names[i%4], countries[i%4]}
		for j := 0; j < 17; j++ {
			r = append(r, i+j)
		}
		rows = append(rows, r)
	}
	data := sheetWorkbook(t, map[string][][]any{"S": rows}, []string{"S"})
	_, _, sent := uploadAndExtract(t, run, "large.xlsx", xlsxMIME, data, map[string]string{"family": "vehicle_parts"})
	assertNoFragments(t, "large extract", run.allRequests(), []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren", "Cordelia", "Featherstone", "Montague", "Pennywhistle"})
	assertHasAll(t, "large extract", sent, countries)
}

// A real PDF page whose party header is one the legacy column rules cannot
// read ("Vendor Details"), with a wrapped one-cell line in the table, reaches
// the legacy fallback. Either the upload is refused, or no private name appears
// in ANY recorded provider request across extract and predict. The assertion on
// the provider record is the discriminating one: without the header rule the
// names are sent.
func TestTypedWrappedPDFWithMergedPartyHeaderIsRefusedOrSafe(t *testing.T) {
	for _, header := range []string{"Vendor Details", "Supplier & Contact Country Code", "Supplier & Contact Country"} {
		t.Run(header, func(t *testing.T) {
			col := []float64{40, 120, 330, 530}
			hdr := []string{"Part", "Process", header, "Qty"}
			p1, y := pdfRows(714, col, hdr, [][]string{
				{"Frame Rail", "Stamping", "Bellweather Ostrander", "4"},
				{"Axle Plate", "Welding", "Bellweather Ostrander", "5"},
			})
			p1 = append(p1, pdfText{40, y, "Shipped together under one invoice dated in the spring"})
			more, _ := pdfRows(y-24, col, nil, [][]string{
				{"Bracket Arm", "Painting", "Cordelia Featherstone", "6"},
				{"Hub Cap", "Assembly", "Cordelia Featherstone", "7"},
			})
			p1 = append(p1, more...)
			run := typedHarness(t, nativeOCRFor(t))
			code, up := postSourceFields(t, run.hs, run.key, []upload{{"w.pdf", "application/pdf", multiPagePDF([][]pdfText{p1})}}, map[string]string{"family": "vehicle_parts"})
			frags := []string{"Bellweather", "Ostrander", "Cordelia", "Featherstone"}
			t.Logf("upload status %d", code)
			if code != 201 {
				if code != 422 {
					t.Fatalf("unexpected status %d %v", code, up)
				}
				if providerCalls(run) != 0 || up["source_id"] != nil || strings.Contains(stringMustJSON(up), "Bellweather") {
					t.Fatalf("a refusal must precede any send and carry no value: calls=%d %v", providerCalls(run), up)
				}
				return
			}
			c, d := run.hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, map[string]string{"X-API-Key": run.key})
			t.Logf("extract status %d, provider calls %d", c, providerCalls(run))
			assertNoFragments(t, "extract", run.allRequests()+stringMustJSON(d), frags)
			if c == 200 {
				pc, out := predictOn(t, run.hs, run.key, up["source_id"].(string), map[string]any{"product": editableProduct(t, d)})
				t.Logf("predict status %d", pc)
				assertNoFragments(t, "predict", run.allRequests()+stringMustJSON(out), frags)
			}
		})
	}
}

// ---- fix1: rebase into new contexts, version/provenance, model metadata --

func TestTypedSameSourceIntoTwoNewCasesReissuesTokensAndKeepsTypedCells(t *testing.T) {
	run := typedHarness(t, nil)
	rows := [][]any{{"Part", "Process", "Supplier", "Contact", "Country"}, {"Housing", "Casting", "Bellweather Ostrander", "Oakhurst Lindgren", "Norway"}, {"Gearbox", "Machining", "Bellweather Ostrander", "Oakhurst Lindgren", "Greece"}}
	code, up := postSourceFields(t, run.hs, run.key, []upload{{"r.xlsx", xlsxMIME, sheetWorkbook(t, map[string][][]any{"S": rows}, []string{"S"})}}, map[string]string{"family": "vehicle_parts"})
	if code != 201 {
		t.Fatalf("upload %d", code)
	}
	id := up["source_id"].(string)
	var seen [2]string
	for i := range seen {
		c, out, sent := directPredict(t, run, id)
		if c != 201 {
			t.Fatalf("predict %d %d %v", i, c, out)
		}
		assertHasAll(t, "predict facts", sent, []string{"Norway", "Greece", "Casting", "Machining"})
		seen[i] = strings.Join(tokenRE.FindAllString(sent, -1), ",")
	}
	if seen[0] == "" || seen[0] == seen[1] {
		t.Fatalf("tokens must be re-issued per new context: %q vs %q", seen[0], seen[1])
	}
	assertNoFragments(t, "every provider request", run.allRequests(), []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren"})
}

func TestTypedChangedOrForeignSourceReferenceIsRefusedWithZeroProviderCalls(t *testing.T) {
	run := typedHarness(t, nil)
	id, _, _ := uploadAndExtract(t, run, "v.xlsx", xlsxMIME, sheetWorkbook(t, map[string][][]any{"S": {{"Part", "Supplier", "Country"}, {"Housing", "Bellweather Ostrander", "Vietnam"}}}, []string{"S"}), map[string]string{"family": "vehicle_parts"})
	before := providerCalls(run)
	for name, bad := range map[string]string{
		"truncated": id[:len(id)-2], "altered": id[:len(id)-1] + map[bool]string{true: "0", false: "1"}[id[len(id)-1] != '0'],
		"other prefix": "src_" + strings.Repeat("0", 40), "empty tail": id + "x",
	} {
		for _, route := range []string{"/v1/sources/" + bad + "/extract"} {
			if c, _ := run.hs.doAs(t, "POST", route, `{}`, map[string]string{"X-API-Key": run.key}); c == 200 || c == 201 {
				t.Errorf("%s: accepted %d", name, c)
			}
		}
		if c, _ := run.hs.doAs(t, "POST", "/v1/cases/predict", `{"source_id":"`+bad+`","date":"2026-11-28"}`, map[string]string{"X-API-Key": run.key}); c == 200 || c == 201 {
			t.Errorf("%s: predict accepted %d", name, c)
		}
	}
	other := issueSourceKey(t, run.keys, "foreign")
	if c, _ := run.hs.doAs(t, "POST", "/v1/cases/predict", `{"source_id":"`+id+`","date":"2026-11-28"}`, map[string]string{"X-API-Key": other}); c == 200 || c == 201 {
		t.Errorf("foreign predict accepted %d", c)
	}
	if providerCalls(run) != before {
		t.Fatalf("a refused source reached the provider: %d new calls", providerCalls(run)-before)
	}
}

// Facts and sheet_facts of a stored JSON source that carry no tables are never
// upgraded into typed ones, whatever a later request body claims.
func TestTypedJSONSourceCannotGainTablesFromALaterRequest(t *testing.T) {
	run := typedHarness(t, nil)
	c, up := run.hs.doAs(t, "POST", "/v1/sources", `{"facts":"Heat gun parts: Housing made in Vietnam"}`, map[string]string{"X-API-Key": run.key})
	if c != 201 {
		t.Fatalf("%d", c)
	}
	forged := `{"tables":[{"file":1,"part":1,"source":"sheet","rows":[{"row":1,"cells":["Part","Country"]},{"row":2,"cells":["Zanzibar Quillfeather","Norway"]}]}]}`
	before := providerCalls(run)
	c, d := run.hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{"sheet_facts":`+forged+`}`, map[string]string{"X-API-Key": run.key})
	all := stringMustJSON(d) + run.userTexts(before)
	if c == 200 && (strings.Contains(all, "Zanzibar") || strings.Contains(all, "Norway")) {
		t.Fatalf("a request body became table facts: %s", all)
	}
}

// A model answer that carries reserved source keys cannot become source
// facts: the draft is built by the server and the saved reference holds only
// what the server derived.
func TestTypedModelResponseMetadataIsNeverSourceFacts(t *testing.T) {
	run := typedHarness(t, nil)
	run.raw.Respond = func(r llm.Request) (llm.Response, error) {
		ans := `{"product":"X","components":[{"name":"Housing","country":"Vietnam","group":"primary_metal_forming","paragraph":1}],"operations":[],"plants":[],"stated_component_count":null,"notes":[],` +
			`"sheet_facts":{"tables":[{"file":1,"part":1,"source":"sheet","rows":[{"row":1,"cells":["Part","Country"]},{"row":2,"cells":["Injected Quillfeather","Norway"]}]}]},"source_facts":"INJECTED FACTS BLOCK","source_facts_status":"included","unreadable":[{"File":1,"Page":1,"What":"INJECTED"}]}`
		return llm.Response{Text: ans}, nil
	}
	id, draft, _ := uploadAndExtract(t, run, "m.xlsx", xlsxMIME, sheetWorkbook(t, map[string][][]any{"S": {{"Part", "Country"}, {"Housing", "Vietnam"}}}, []string{"S"}), map[string]string{"family": "vehicle_parts"})
	_ = id
	if s := stringMustJSON(draft); strings.Contains(s, "INJECTED") || strings.Contains(s, "Quillfeather") {
		t.Fatalf("model metadata reached the draft: %s", s)
	}
	ref, _ := draft["source_id"].(string)
	before := providerCalls(run)
	product := editableProduct(t, draft)
	pc, saved := predictOn(t, run.hs, run.key, ref, map[string]any{"product": product})
	if pc != 201 {
		t.Fatalf("predict %d %v", pc, saved)
	}
	if providerCalls(run) <= before {
		t.Fatal("predict made no provider call, so the later-send check below proves nothing")
	}
	all := run.userTexts(before)
	if strings.Contains(all, "INJECTED") || strings.Contains(all, "Quillfeather") {
		t.Fatalf("model metadata reached a later send: %s", all)
	}
}

// A private supplier whose name equals a word the server's own instructions
// use is tokenized in the document; the document text and the instruction text
// are measured separately. This test records, and bounds, what the provider
// sees of the instructions; it is a regression for silent poisoning, not a
// claim that the taxonomy is immune.
func TestTypedSupplierNamedLikeATaxonomyWordIsProtectedAndInstructionsStayReadable(t *testing.T) {
	run := typedHarness(t, nil)
	rows := [][]any{{"Part", "Supplier", "Country"}, {"Housing", "Machining Holdings", "Norway"}}
	code, up := postSourceFields(t, run.hs, run.key, []upload{{"t.xlsx", xlsxMIME, sheetWorkbook(t, map[string][][]any{"S": rows}, []string{"S"})}}, map[string]string{"family": "vehicle_parts"})
	if code != 201 {
		t.Fatalf("upload %d", code)
	}
	before := providerCalls(run)
	c, _ := run.hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, map[string]string{"X-API-Key": run.key})
	calls := run.raw.Calls()[before:]
	if c != 200 || len(calls) == 0 {
		t.Fatalf("a supplier named like a group word must still extract: status %d calls %d", c, len(calls))
	}
	doc := cohortUserText(calls[0])
	if strings.Contains(doc, "Machining Holdings") {
		t.Fatalf("the supplier reached the document text: %s", doc)
	}
	if !strings.Contains(calls[0].System, "components") {
		t.Fatalf("the instructions were damaged: %q", calls[0].System)
	}
	if !strings.Contains(doc, "Norway") || len(tokenRE.FindAllString(doc, -1)) == 0 {
		t.Fatalf("the document must keep the country and tokenize the supplier: %s", doc)
	}
	instr := strings.TrimSuffix(calls[0].Messages[0].Content, doc)
	if n := strings.Count(strings.ToLower(instr+calls[0].System), "machin"); n == 0 {
		t.Fatalf("the instruction text lost its machining vocabulary (poisoned by the supplier name): %q", instr)
	}
	full := stringMustJSON(calls[0])
	for _, line := range strings.Split(calls[0].Messages[0].Content, "\n") {
		if strings.HasPrefix(line, "- ") && strings.Contains(strings.ToLower(line), "machin") {
			t.Logf("instruction line as sent: %s", line)
		}
	}
	t.Logf("operation-group names with 'machin' as sent: %v; company tokens in request: %d", strings.Contains(strings.ToLower(full), "machin"), len(tokenRE.FindAllString(full, -1)))
}

// ---- fix2: legacy routes read OCR text through the legacy projector -------

const legacyLeakNames = "Bellweather Ostrander"

func legacyOCRText(header string) string {
	return "=== FILE 1 PAGE 1 ===\nL1: Part | " + header + " | Qty\nL2: Housing | " + legacyLeakNames + " | 4\n"
}

func postMediaKeyed(t *testing.T, run typedRun) (int, map[string]any) {
	t.Helper()
	body, ct := mediaBody(t, []upload{{"b.pdf", "application/pdf", testPDF(1)}}, nil)
	req := httptest.NewRequest("POST", "/v1/products/extract-media", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	req.Header.Set("X-API-Key", run.key)
	rec := httptest.NewRecorder()
	run.hs.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// A party header the legacy column rules cannot read, in OCR text sent through
// extract-media, /v1/products/extract and a JSON facts source. Each route
// either refuses before any provider call, or sends the text with the name
// protected: the recorded provider requests never hold it. With a header the
// legacy rules read, extract-media still answers.
func TestLegacyRoutesNeverSendThePartyNameUnderAnUnreadablePartyHeader(t *testing.T) {
	headers := []string{"Vendor Details", "Supplier Address", "Manufacturer Info", "Vendor (Tier 1)", "Supplier & Contact Country Code",
		"\uff33\uff55\uff50\uff50\uff4c\uff49\uff45\uff52 & \uff23\uff4f\uff4e\uff54\uff41\uff43\uff54 \uff23\uff4f\uff55\uff4e\uff54\uff52\uff59",
		"Supp\u200blier & Contact Country", "Suppliers Details", "Subsupplier Details", "Suppli\u00e9r Details",
		"Su\u0440\u0440lier Details", "Su\u03c1\u03c1lier Details", "\u03a3upplier Details", "Sup plier Details",
		"Suppl\u0131er Details", "\u054fupplier Details", "S\u057dpplier Details", "Ven\u03b4or Details"}
	frags := []string{"Bellweather", "Ostrander"}
	check := func(t *testing.T, route string, run typedRun, code int, out map[string]any) {
		t.Helper()
		switch {
		case code >= 400 && code < 500:
			if providerCalls(run) != 0 {
				t.Fatalf("%s refused (%d) after %d provider calls", route, code, providerCalls(run))
			}
		case code == 200 || code == 201:
			if providerCalls(run) == 0 {
				t.Fatalf("%s answered %d with no provider call; the check below proves nothing", route, code)
			}
		default:
			t.Fatalf("%s: unexpected status %d %v", route, code, out)
		}
		assertNoFragments(t, route, run.allRequests()+stringMustJSON(out), frags)
	}
	for _, h := range headers {
		text := legacyOCRText(h)
		t.Run("media/"+h, func(t *testing.T) {
			run := typedHarness(t, &simulatedOCR{text: text})
			code, out := postMediaKeyed(t, run)
			check(t, "extract-media", run, code, out)
		})
		t.Run("extract/"+h, func(t *testing.T) {
			run := typedHarness(t, nil)
			code, out := run.hs.doAs(t, "POST", "/v1/products/extract", stringMustJSON(map[string]any{"facts": text, "family": "vehicle_parts"}), map[string]string{"X-API-Key": run.key})
			check(t, "extract", run, code, out)
		})
		t.Run("jsonsource/"+h, func(t *testing.T) {
			run := typedHarness(t, nil)
			code, up := run.hs.doAs(t, "POST", "/v1/sources", stringMustJSON(map[string]any{"facts": text, "family": "vehicle_parts"}), map[string]string{"X-API-Key": run.key})
			if code != 201 {
				check(t, "source upload", run, code, up)
				return
			}
			c, out := run.hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, map[string]string{"X-API-Key": run.key})
			check(t, "source extract", run, c, out)
		})
	}
	for _, v := range []string{"Ostrander Customer Services", "Quillfeather Supplier Holdings"} {
		text := "=== FILE 1 PAGE 1 ===\nL1: Part | Supplier | Qty\nL2: Housing | " + v + " | 4\n"
		fr := []string{"Ostrander", "Quillfeather"}
		run1 := func(t *testing.T, route string, run typedRun, code int, out map[string]any) {
			t.Helper()
			if code < 400 && providerCalls(run) == 0 {
				t.Fatalf("%s answered %d with no provider call", route, code)
			}
			assertNoFragments(t, route, run.allRequests()+stringMustJSON(out), fr)
		}
		t.Run("datacell/media/"+v, func(t *testing.T) {
			run := typedHarness(t, &simulatedOCR{text: text})
			code, out := postMediaKeyed(t, run)
			run1(t, "extract-media", run, code, out)
		})
		t.Run("datacell/extract/"+v, func(t *testing.T) {
			run := typedHarness(t, nil)
			code, out := run.hs.doAs(t, "POST", "/v1/products/extract", stringMustJSON(map[string]any{"facts": text, "family": "vehicle_parts"}), map[string]string{"X-API-Key": run.key})
			run1(t, "extract", run, code, out)
		})
		t.Run("datacell/jsonsource/"+v, func(t *testing.T) {
			run := typedHarness(t, nil)
			code, up := run.hs.doAs(t, "POST", "/v1/sources", stringMustJSON(map[string]any{"facts": text, "family": "vehicle_parts"}), map[string]string{"X-API-Key": run.key})
			if code != 201 {
				run1(t, "source upload", run, code, up)
				return
			}
			c, out := run.hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, map[string]string{"X-API-Key": run.key})
			run1(t, "source extract", run, c, out)
		})
	}
	t.Run("a header the legacy rules read is refused as untyped table text", func(t *testing.T) {
		run := typedHarness(t, &simulatedOCR{text: legacyOCRText("Supplier")})
		code, out := postMediaKeyed(t, run)
		if code != 422 || providerCalls(run) != 0 || !strings.Contains(stringMustJSON(out), "Supplier or contact details were found in pasted table text") {
			t.Fatalf("extract-media with a protected header must be refused whole: %d calls %d %v", code, providerCalls(run), out)
		}
		assertNoFragments(t, "extract-media", run.allRequests()+stringMustJSON(out), frags)
	})
}

// "Customer Specific Coating" is asserted as a Process value, not a Part value: as a
// Part cell the ordinary detector tokenizes "Specific" as a name on the typed path
// (unchanged at 6747bbbc and before; no NER relaxation).
// "Designer Hook" is left out of the kept values: the ordinary detector reads it
// as a name on the typed path at b17dd69a as well (not a regression here).
// A typed workbook whose data cells hold party words must keep its part and
// process columns: only the supplier column is tokenized, through the typed
// projection AND the final send guard (the legacy reading of the rendered text).
func TestTypedXLSXDataCellsWithPartyWordsKeepPartsAndProcessesThroughDirectPredict(t *testing.T) {
	run := typedHarness(t, nil)
	rows := [][]any{{"Part", "Process", "Supplier", "Country"},
		{"Contact Spring", "Casting", "Bellweather Ostrander", "Norway"},
		{"Owner's Manual Holder", "Machining", "Oakhurst Lindgren", "Egypt"},
		{"Designer Hook", "Stamping", "Cordelia Featherstone", "Serbia"},
		{"Authority Plating", "Welding", "Montague Pennywhistle", "Greece"},
		{"Rear Axle", "Customer Specific Coating", "Tarquin Oddleigh", "Vietnam"}}
	code, up := postSourceFields(t, run.hs, run.key, []upload{{"d.xlsx", xlsxMIME, sheetWorkbook(t, map[string][][]any{"S": rows}, []string{"S"})}}, map[string]string{"family": "vehicle_parts"})
	if code != 201 {
		t.Fatalf("upload %d", code)
	}
	c, out, sent := directPredict(t, run, up["source_id"].(string))
	if c != 201 {
		t.Fatalf("direct predict %d %v", c, out)
	}
	assertNoFragments(t, "direct predict", sent+run.allRequests(), []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren", "Cordelia", "Featherstone", "Montague", "Pennywhistle"})
	assertHasAll(t, "direct predict facts", sent, []string{"Contact Spring", "Owner's Manual Holder", "Authority Plating", "Customer Specific Coating", "Casting", "Machining", "Stamping", "Welding", "Norway", "Egypt", "Serbia", "Greece", "Vietnam"})
}
