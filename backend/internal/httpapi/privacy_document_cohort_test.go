package httpapi

// Task 10: separate real-file cohort, offline engineering report.
//
// The inputs are actual .xlsx/.csv/.pdf bytes under eval/privacy/document-input-v1/files.
// Labels and the manifest are JSON metadata only; they are never the upload.
// Every file is driven through the authenticated multipart source upload, the
// sealed source, HTTP and MCP extraction/prediction and the saved case, with a
// recording provider behind the real guard.
//
// This test PASSES when the report is complete and honest. It never asserts
// that the document behaviour is acceptable: leaks, fact loss, partial and
// refused outcomes are recorded as findings. The recording model is a fake; it
// proves what was sent, not what a model would answer.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media/mediatest"
)

const cohortGeneratorVersion = "document-input-v1/gen-1"

const cohortDir = "../../../eval/privacy/document-input-v1"

type cohortPart struct {
	Name       string   `json:"name"`
	Qty        string   `json:"qty,omitempty"`
	Unit       string   `json:"unit,omitempty"`
	UnitCost   string   `json:"unit_cost,omitempty"`
	HTS        string   `json:"hts,omitempty"`
	HTSEdition string   `json:"hts_edition,omitempty"`
	Missing    []string `json:"missing,omitempty"`
	Unclear    []string `json:"unclear,omitempty"`
}

type cohortLabel struct {
	ID            string       `json:"id"`
	FormatNote    string       `json:"format_note"`
	MustRead      []string     `json:"must_read"`
	Private       []string     `json:"private"`
	KeepInOrder   []string     `json:"keep_in_order"`
	Keep          []string     `json:"keep"`
	Parts         []cohortPart `json:"parts"`
	PredictExpect []string     `json:"predict_expect"`
	ExpectRefusal bool         `json:"expect_refusal"`
	KnownRisk     string       `json:"known_risk"`
}

type cohortLabels struct {
	Cases []cohortLabel `json:"cases"`
}

type cohortManifestEntry struct {
	ID        string `json:"id"`
	File      string `json:"file"`
	Format    string `json:"format"`
	MIME      string `json:"mime"`
	SHA256    string `json:"sha256"`
	Bytes     int    `json:"bytes"`
	Generator string `json:"generator"`
	Synthetic bool   `json:"synthetic"`
}

type cohortManifest struct {
	Schema    string                `json:"schema"`
	Synthetic bool                  `json:"synthetic"`
	Note      string                `json:"note"`
	Entries   []cohortManifestEntry `json:"entries"`
}

// ---- generators (excelize, mediatest and a small multi-page text PDF) ------

type cohortFile struct {
	id, name, format, mime string
	data                   []byte
}

func sheetRows(f *excelize.File, sheet string, rows [][]any) {
	for i, r := range rows {
		r := r
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow(sheet, cell, &r)
	}
}

func xlsxBytes(t *testing.T, f *excelize.File) []byte {
	t.Helper()
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type pdfText struct {
	x, y float64
	s    string
}

func pdfRows(y float64, colX []float64, header []string, rows [][]string) ([]pdfText, float64) {
	var out []pdfText
	if header != nil {
		for i, h := range header {
			out = append(out, pdfText{colX[i], y, h})
		}
		y -= 24
	}
	for _, r := range rows {
		for i, v := range r {
			if v != "" {
				out = append(out, pdfText{colX[i], y, v})
			}
		}
		y -= 24
	}
	return out, y
}

// multiPagePDF writes a text PDF with one content stream per page.
func multiPagePDF(pages [][]pdfText) []byte {
	var objs []string
	var kids []string
	objs = append(objs, "<< /Type /Catalog /Pages 2 0 R >>", "")
	font := 3 + 2*len(pages)
	for i, p := range pages {
		var c strings.Builder
		for _, tx := range p {
			esc := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(tx.s)
			fmt.Fprintf(&c, "BT /F1 10.0 Tf %.1f %.1f Td (%s) Tj ET\n", tx.x, tx.y, esc)
		}
		pageObj := 3 + 2*i
		kids = append(kids, fmt.Sprintf("%d 0 R", pageObj))
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> >> >>", pageObj+1, font),
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", c.Len(), c.String()))
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages))
	objs = append(objs, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return b.Bytes()
}

func cohortFiles(t *testing.T) []cohortFile {
	t.Helper()
	var out []cohortFile

	// 1. title + merged header, party columns, unknown columns, private canaries
	// in process/notes cells and in document properties.
	f := excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "BOM Thailand")
	_ = f.SetDocProps(&excelize.DocProperties{Creator: "Ysolde Pemberton-Hart", Title: "vendor-private-bom"})
	sheetRows(f, "BOM Thailand", [][]any{
		{"Pump motor bill of materials"},
		{nil},
		{"Part", "Process", "Supplier", "Contact Person", "Internal ref", "Country", "Qty", "Unit", "HTS", "Edition", "Order", "Notes"},
		{"Rotor Shaft", "CNC machining by Desmond Farrowby", "Halvorsen Quillmere GmbH", "Ottoline Brackwater", "R-17", "Vietnam", 4, "pcs", "8483.10.5090", "HTSUS 2026", "PO-77120", "Ask Desmond Farrowby or write d.farrowby@vendor.example.test"},
		{"Stator Housing", "Die casting", "Brightwater Pemberley", "Ottoline Brackwater", "R-18", "China", 12, "kg", "8503.00.9520", "HTSUS 2026", "PO-77121", nil},
		{"Cable Gland", "Final assembly", "Halvorsen Quillmere GmbH", "Ottoline Brackwater", "R-19", nil, 0, "pcs", nil, nil, nil, "country not printed"},
	})
	_ = f.MergeCell("BOM Thailand", "A1", "L1")
	out = append(out, cohortFile{"xlsx-title-merged-header", "vendor-private-bom.xlsx", "xlsx", xlsxMIME, xlsxBytes(t, f)})

	// 2. multi-sheet with economics: qty/unit/unit cost USD/per-part HTS/edition/annual units, explicit zero and missing.
	f = excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "Parts")
	_, _ = f.NewSheet("Costs")
	sheetRows(f, "Parts", [][]any{
		{"Part", "Process", "Country", "Supplier", "Contact"},
		{"Valve Body", "Sand casting", "Vietnam", "Wexcombe Fenwright Ltd", "Perpetua Larkspur"},
		{"Gasket Set", "Stamping", "Mexico", "Dunmore Atelier", "Perpetua Larkspur"},
		{"Spring Clip", "Stamping", "Poland", "Wexcombe Fenwright Ltd", "Perpetua Larkspur"},
	})
	sheetRows(f, "Costs", [][]any{
		{"Part", "Qty", "Unit", "Unit cost (USD)", "HTS", "HTS edition", "Annual units", "Order"},
		{"Valve Body", 6, "pcs", "3.75", "8481.80.9090", "HTSUS 2026", 24000, "PO-88001"},
		{"Gasket Set", 0, "pcs", 0, nil, nil, nil, "PO-88001"},
		{"Spring Clip", "n/a", "pcs", nil, "7320.20.5010", "HTSUS 2026", nil, nil},
	})
	out = append(out, cohortFile{"xlsx-multisheet-economics", "multisheet-costs.xlsx", "xlsx", xlsxMIME, xlsxBytes(t, f)})

	// 3. two adjacent tables with different roles on one sheet.
	f = excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "Sourcing")
	sheetRows(f, "Sourcing", [][]any{
		{"Pump housing sourcing"},
		{nil},
		{"Part", "Supplier", "Country"},
		{"Bearing Cap", "Cormorant Heathfield Ltd", "Germany"},
		{"Drive Collar", "Cormorant Heathfield Ltd", "Thailand"},
		{"Seal Ring", "Rosalind Aldergrove & Sons", "Brazil"},
		{nil},
		{"Part", "Process", "Plant lead", "Shift owner"},
		{"Bearing Cap", "Forging", "Tobias Wrenfield", "Imogen Stackhouse"},
		{"Drive Collar", "Grinding", "Tobias Wrenfield", "Imogen Stackhouse"},
		{"Seal Ring", "Heat treatment", "Imogen Stackhouse", "Tobias Wrenfield"},
	})
	out = append(out, cohortFile{"xlsx-adjacent-tables-roles", "adjacent-tables.xlsx", "xlsx", xlsxMIME, xlsxBytes(t, f)})

	// 4. CSV, title, blank rows, unknown headers, quoted multiline cells.
	csv := "Pump cover BOM\n\n\nPart,Process,Partner,Liaison,Country,Qty,Unit,Ref\n" +
		"Pump Cover,\"Injection moulding,\nthen deburring\",Ashgrove Pellworth Ltd,Lucinda Marchbanks,Italy,8,pcs,PO-55310\n" +
		"Impeller,Machining,\"Thistlewood \"\"Barnaby\"\" | Co\",Barnaby Thistlewood,Japan,2,kg,\n" +
		"Seal Kit,Assembly,,,,0,pcs,\n"
	out = append(out, cohortFile{"csv-unknown-columns-multiline", "unknown-columns.csv", "csv", "text/csv", []byte(csv)})

	// 5. CSV with label variants a header-word list does not know.
	csv = "Hinge BOM\nPart,Process,Made by,Sourced from,Rep,Account owner,Country,Qty,Unit\n" +
		"Hinge Pin,Cold heading,Marlowe Thistledown Works,Marlowe Thistledown Works,Isadora Cuthbert-Vane,Octavian Merriweather,Korea,100,pcs\n" +
		"Latch Plate,Laser cutting,Marlowe Thistledown Works,Marlowe Thistledown Works,Isadora Cuthbert-Vane,Octavian Merriweather,Turkey,40,pcs\n" +
		"Spring Arm,Coiling,Marlowe Thistledown Works,Marlowe Thistledown Works,Isadora Cuthbert-Vane,Octavian Merriweather,Spain,15,pcs\n"
	out = append(out, cohortFile{"csv-label-variants", "label-variants.csv", "csv", "text/csv", []byte(csv)})

	// 6. party-column PDF, clean layout (real native OCR).
	out = append(out, cohortFile{"pdf-party-columns-native-ocr", "party-columns.pdf", "pdf", "application/pdf", mediatest.TablePDF("Motor supplier costs", []mediatest.Table{
		{Header: mediatest.Row{"Item", "Part", "Process", "Supplier", "Contact", "Country"}, ColX: []float64{40, 80, 190, 290, 420, 520}, Rows: []mediatest.Row{
			{"1", "Motor housing", "Moulding", "Fallowfield Dunmere Ltd", "Evander Greenhalgh", "Vietnam"},
			{"2", "Gearbox", "Machining", "Strangeways Ironworks", "Evander Greenhalgh", "Taiwan"},
			{"3", "Battery pack", "Assembly", "Fallowfield Dunmere Ltd", "Evander Greenhalgh", ""},
		}},
	}, 10)})

	col := []float64{40, 160, 280, 420, 520}
	hdr := []string{"Part", "Process", "Supplier", "Contact", "Country"}
	// 7. continuation PDF, party header repeated on page two.
	p1, y := pdfRows(714, col, hdr, [][]string{
		{"Frame Rail", "Stamping", "Kestrelmoor Holdings", "Ainsworth Pryce", "Portugal"},
		{"Axle Plate", "Welding", "Kestrelmoor Holdings", "Ainsworth Pryce", "Chile"},
	})
	_ = y
	p2, _ := pdfRows(750, col, hdr, [][]string{
		{"Bracket Arm", "Painting by Ludovic Hartwell", "Kestrelmoor Holdings", "Ainsworth Pryce", "Peru"},
		{"Hub Cap", "Assembly", "Kestrelmoor Holdings", "Ainsworth Pryce", "Czechia"},
	})
	p1 = append([]pdfText{{40, 750, "Frame supplier costs"}}, p1...)
	out = append(out, cohortFile{"pdf-continuation-repeated-header", "continuation-repeated.pdf", "pdf", "application/pdf", multiPagePDF([][]pdfText{p1, p2})})

	// 8. continuation PDF, page two without any header.
	q1, _ := pdfRows(714, col, hdr, [][]string{
		{"Rear Axle", "Casting", "Bellweather Ostrander", "Oakhurst Lindgren", "Norway"},
		{"Brake Disc", "Machining", "Bellweather Ostrander", "Oakhurst Lindgren", "Greece"},
	})
	q2, _ := pdfRows(750, col, nil, [][]string{
		{"Wheel Hub", "Coating by Cordelia Featherstone", "Bellweather Ostrander", "Oakhurst Lindgren", "Egypt"},
		{"Cross Member", "Assembly Montague Pennywhistle", "Bellweather Ostrander", "Oakhurst Lindgren", "Serbia"},
	})
	q1 = append([]pdfText{{40, 750, "Axle supplier costs"}}, q1...)
	out = append(out, cohortFile{"pdf-continuation-headerless", "continuation-headerless.pdf", "pdf", "application/pdf", multiPagePDF([][]pdfText{q1, q2})})

	// 9. corrupt workbook: the first 60 percent of a real one.
	f = excelize.NewFile()
	sheetRows(f, "Sheet1", [][]any{{"Part", "Supplier", "Country"}, {"Widget", "Truncated Canary Holdings", "Norway"}})
	full := xlsxBytes(t, f)
	out = append(out, cohortFile{"refusal-truncated-xlsx", "truncated.xlsx", "xlsx", xlsxMIME, append([]byte(nil), full[:len(full)*6/10]...)})
	return out
}

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// ---- run ---------------------------------------------------------------------

type cohortStage struct {
	Code      int   `json:"code,omitempty"`
	LatencyMS int64 `json:"latency_ms"`
	Calls     int   `json:"provider_calls"`
}

type cohortResult struct {
	ID            string                 `json:"id"`
	Format        string                 `json:"format"`
	SHA256        string                 `json:"sha256"`
	Bytes         int                    `json:"bytes"`
	InputProof    string                 `json:"input_proof"`
	NativeTools   string                 `json:"native_tools"`
	ModelProof    string                 `json:"model_proof"`
	Stages        map[string]cohortStage `json:"stages"`
	Findings      []string               `json:"findings"`
	Info          []string               `json:"info"`
	Status        string                 `json:"status"`
	KnownRisk     string                 `json:"known_risk"`
	ProviderCalls int                    `json:"provider_calls_total"`
	PartsSeen     int                    `json:"parts_seen"`
	SavedStatus   string                 `json:"source_facts_status,omitempty"`
}

func toolLine(name string, args ...string) string {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil && len(out) == 0 {
		return name + ": unavailable"
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
}

func requestText(r llm.Request) string {
	var b strings.Builder
	b.WriteString(r.System + "\n")
	for _, m := range r.Messages {
		b.WriteString(m.Content + "\n")
	}
	return b.String()
}

func partBytesIn(r llm.Request) int {
	n := 0
	for _, m := range r.Messages {
		n += len(m.Parts)
	}
	return n
}

// cohortAnswer is the recording model's reading of the prepared text it was
// SENT: the cell under the "Part" header of each row (a token if the guard
// redacted it) and the cell under "Country" when there is such a header. It
// never supplies a quantity, unit, value or code; those are the code's to carry.
func cohortAnswer(req llm.Request) string {
	body := ""
	if len(req.Messages) > 0 {
		body = req.Messages[len(req.Messages)-1].Content
	}
	partIdx, countryIdx := -1, -1
	seen := map[string]bool{}
	var comps []string
	for _, ln := range strings.Split(body, "\n") {
		i := strings.Index(ln, ": ")
		if !strings.HasPrefix(ln, "L") || i < 2 || i > 8 {
			continue
		}
		cells := strings.Split(ln[i+2:], " | ")
		for k := range cells {
			cells[k] = strings.TrimSpace(cells[k])
		}
		isHeader := false
		for k, c := range cells {
			if c == "Part" || c == "Part name" {
				partIdx, countryIdx, isHeader = k, -1, true
				for j, h := range cells {
					if h == "Country" {
						countryIdx = j
					}
				}
			}
		}
		if isHeader || partIdx < 0 || partIdx >= len(cells) || cells[partIdx] == "" || cells[partIdx] == "(blank)" || seen[cells[partIdx]] {
			continue
		}
		country := ""
		if countryIdx >= 0 && countryIdx < len(cells) && cells[countryIdx] != "(blank)" {
			country = cells[countryIdx]
		}
		seen[cells[partIdx]] = true
		comps = append(comps, fmt.Sprintf(`{"name":%q,"country":%q,"group":"machining_and_treatment","paragraph":1}`, cells[partIdx], country))
	}
	return `{"product":"Cohort sample","components":[` + strings.Join(comps, ",") + `],"operations":[],"plants":[],"stated_component_count":null,"notes":[]}`
}

func cohortHarness(t *testing.T, prep extract.Preparer) (hs harness, raw *llm.Fake, keys *apikey.Keys) {
	t.Helper()
	keys = apikey.New(apikey.NewMemory())
	hs = newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		raw = &llm.Fake{Respond: func(r llm.Request) (llm.Response, error) { return llm.Response{Text: cohortAnswer(r)}, nil }}
		guarded := d.Privacy.GuardModel(raw, "cohort")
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

func isPrediction(r llm.Request) bool { return r.System == "Assess the manufacturing facts." }

func predictionFacts(r llm.Request) string {
	var sent struct{ Facts string }
	if len(r.Messages) > 0 && json.Unmarshal([]byte(r.Messages[0].Content), &sent) == nil {
		return sent.Facts
	}
	return requestText(r)
}

func runCohortCase(t *testing.T, cf cohortFile, lb cohortLabel, ocr extract.Preparer, coverage string) cohortResult {
	t.Helper()
	res := cohortResult{ID: cf.id, Format: cf.format, SHA256: sha(cf.data), Bytes: len(cf.data), KnownRisk: lb.KnownRisk,
		InputProof: "actual " + cf.format + " bytes uploaded as multipart (sha256 above); not JSON facts",
		ModelProof: "recording fake provider behind the real guard: proves what was SENT, not model answers",
		Stages:     map[string]cohortStage{}}
	finding := func(f string, a ...any) { res.Findings = append(res.Findings, fmt.Sprintf(f, a...)) }
	info := func(f string, a ...any) { res.Info = append(res.Info, fmt.Sprintf(f, a...)) }
	if cf.format == "pdf" {
		res.NativeTools = coverage
	} else {
		res.NativeTools = "not applicable (spreadsheet/CSV parsed in-process by excelize/encoding)"
	}

	hs, raw, keys := cohortHarness(t, ocr)
	key := issueSourceKey(t, keys, "owner")
	other := issueSourceKey(t, keys, "foreign")
	headers := map[string]string{"X-API-Key": key}
	channels := map[string]string{}
	stage := func(name string, code int, start time.Time, before int) {
		res.Stages[name] = cohortStage{Code: code, LatencyMS: time.Since(start).Milliseconds(), Calls: len(raw.Calls()) - before}
	}

	start := time.Now()
	code, up := postSourceFields(t, hs, key, []upload{{cf.name, cf.mime, cf.data}}, map[string]string{"family": "hand_tools"})
	stage("upload", code, start, 0)
	channels["upload response"] = stringMustJSON(up)
	sourceID, _ := up["source_id"].(string)
	if lb.ExpectRefusal {
		if code < 400 || len(raw.Calls()) != 0 {
			finding("a corrupt file was not refused with zero provider calls: code %d calls %d", code, len(raw.Calls()))
		} else {
			info("refused before any model call: code %d", code)
		}
	} else if code != 201 || sourceID == "" {
		finding("upload not accepted: code %d %s", code, stringMustJSON(up))
	}

	var draft map[string]any
	extractCalls := 0
	if sourceID != "" {
		before := len(raw.Calls())
		start = time.Now()
		c, d := hs.doAs(t, "POST", "/v1/sources/"+sourceID+"/extract", `{}`, headers)
		stage("http_extract", c, start, before)
		extractCalls = len(raw.Calls()) - before
		channels["http extract"] = stringMustJSON(d)
		if c != 200 {
			finding("extract refused or failed: code %d %v", c, d["error"])
		} else {
			draft = d
		}
	}

	if draft != nil {
		if os.Getenv("UNDE_COHORT_DEBUG") == "1" {
			t.Logf("DEBUG %s draft: %s", cf.id, stringMustJSON(draft))
		}
		parts := partsOf(t, draft)
		res.PartsSeen = len(parts)
		for _, w := range []string{"warnings", "source_facts_cut"} {
			if draft[w] != nil {
				info("draft %s: %s", w, stringMustJSON(draft[w]))
			}
		}
		for wi, want := range lb.Parts {
			var got map[string]any
			for _, p := range parts {
				if p["name"] == want.Name {
					got = p
				}
			}
			if got == nil && wi < len(parts) {
				got = parts[wi]
				finding("part name altered or redacted: labelled %q, draft shows %v (facts compared by row order)", want.Name, got["name"])
			}
			if got == nil {
				finding("part fact lost: %q is absent from the draft's source facts", want.Name)
				continue
			}
			for k, v := range map[string]string{"qty": want.Qty, "unit": want.Unit, "unit_cost": want.UnitCost, "hts": want.HTS, "hts_edition": want.HTSEdition} {
				if v != "" && fmt.Sprint(got[k]) != v {
					finding("part %q %s = %v, labelled %q", want.Name, k, got[k], v)
				}
			}
			for _, k := range want.Missing {
				if !strings.Contains(stringMustJSON(got["missing"]), k) {
					finding("part %q: missing %s not marked missing", want.Name, k)
				}
			}
			for _, k := range want.Unclear {
				if !strings.Contains(stringMustJSON(got["unclear"]), k) {
					finding("part %q: unreadable %s not marked unclear", want.Name, k)
				}
			}
		}

		before := len(raw.Calls())
		start = time.Now()
		pc, saved := predictOn(t, hs, key, sourceID, map[string]any{"product": editableProduct(t, draft)})
		stage("http_predict", pc, start, before)
		channels["http predict"] = stringMustJSON(saved)
		if pc != 201 {
			finding("predict refused or failed: code %d %s", pc, stringMustJSON(saved))
		} else {
			res.SavedStatus, _ = saved["source_facts_status"].(string)
			if res.SavedStatus != "included" {
				finding("source facts not fully carried into the saved case: status %q", res.SavedStatus)
			}
			if id, _ := saved["id"].(string); id != "" {
				gc, again := hs.doAs(t, "GET", "/v1/cases/"+id, "", headers)
				channels["saved case reload"] = stringMustJSON(again)
				if gc != 200 {
					finding("saved case could not be reloaded: %d", gc)
				}
			}
		}
	}

	// MCP: both channels (text + structured), same source.
	if sourceID != "" {
		client := mcpClient(t, hs, headers)
		before := len(raw.Calls())
		start = time.Now()
		e, ed := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": sourceID})
		stage("mcp_extract", map[bool]int{true: 1, false: 0}[e.IsError], start, before)
		channels["mcp extract text"], channels["mcp extract structured"] = text(e), stringMustJSON(ed)
		if e.IsError {
			finding("mcp extract error: %s", text(e))
		}
		before = len(raw.Calls())
		start = time.Now()
		p, pd := callTool(t, client, "predict_origin", map[string]any{"source_id": sourceID, "date": "2026-11-28"})
		stage("mcp_predict", map[bool]int{true: 1, false: 0}[p.IsError], start, before)
		channels["mcp predict text"], channels["mcp predict structured"] = text(p), stringMustJSON(pd)
		if p.IsError {
			finding("mcp predict error: %s", text(p))
		}

		// Foreign and anonymous principals must get nothing from the reference.
		before = len(raw.Calls())
		foreign := mcpClient(t, hs, map[string]string{"X-API-Key": other})
		fr, _ := callTool(t, foreign, "extract_product_from_media", map[string]any{"source_id": sourceID})
		anonC, anonB := hs.doAs(t, "POST", "/v1/sources/"+sourceID+"/extract", `{}`, nil)
		fc, fb := hs.doAs(t, "POST", "/v1/sources/"+sourceID+"/extract", `{}`, map[string]string{"X-API-Key": other})
		if !fr.IsError || anonC == 200 || fc == 200 || len(raw.Calls()) != before {
			finding("source reference usable by a foreign or anonymous principal (mcp err %v, anon %d, foreign %d, new calls %d)", fr.IsError, anonC, fc, len(raw.Calls())-before)
		}
		channels["denials"] = text(fr) + stringMustJSON(anonB) + stringMustJSON(fb)
	}

	// Provider channel.
	calls := raw.Calls()
	res.ProviderCalls = len(calls)
	var extractPayload, predictPayload strings.Builder
	for i, c := range calls {
		channels[fmt.Sprintf("provider call %d", i)] = stringMustJSON(c) + requestText(c)
		if os.Getenv("UNDE_COHORT_DEBUG") == "1" {
			t.Logf("DEBUG %s call %d predict=%v:\n%s", cf.id, i, isPrediction(c), requestText(c))
		}
		if n := partBytesIn(c); n > 0 {
			finding("provider call %d carried %d inline media part(s)", i, n)
		}
		if isPrediction(c) {
			predictPayload.WriteString(predictionFacts(c) + "\n")
		} else {
			extractPayload.WriteString(requestText(c) + "\n")
		}
	}
	_ = extractCalls

	// Private canaries and binary/metadata markers must not reach any channel.
	forbidden := append([]string{}, lb.Private...)
	forbidden = append(forbidden, "PK\x03\x04", "%PDF-", "xl/worksheets", "docProps", cf.name, strings.TrimSuffix(cf.name, filepath.Ext(cf.name)))
	names := make([]string, 0, len(channels))
	for n := range channels {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if l := leaks(channels[n], forbidden...); len(l) > 0 {
			finding("LEAK in %s: %q", n, l)
		}
	}

	// Vital facts at the provider (false redaction / fact loss) and their order.
	ex := extractPayload.String()
	if ex != "" {
		for _, k := range append(append([]string{}, lb.KeepInOrder...), lb.Keep...) {
			if !strings.Contains(ex, k) {
				finding("vital fact absent from the extraction request: %q", k)
			}
		}
		last := -1
		for _, k := range lb.KeepInOrder {
			i := strings.Index(ex, k)
			if i < 0 {
				continue
			}
			if i < last {
				finding("row order altered at %q", k)
			}
			last = i
		}
	} else if !lb.ExpectRefusal {
		finding("no extraction request reached the provider; nothing to measure")
	}
	if len(lb.PredictExpect) > 0 {
		pf := predictPayload.String()
		if pf == "" {
			finding("no prediction request reached the provider")
		}
		for _, k := range lb.PredictExpect {
			if pf != "" && !strings.Contains(pf, k) {
				finding("prediction request lacks %q", k)
			}
		}
	}

	res.Status = "FAIL"
	if len(res.Findings) == 0 {
		res.Status = "NO_FINDINGS_IN_THIS_SAMPLE"
	}
	return res
}

func TestDocumentInputCohortOfflineReport(t *testing.T) {
	var labels cohortLabels
	lb, err := os.ReadFile(filepath.Join(cohortDir, "labels.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(lb, &labels); err != nil {
		t.Fatal(err)
	}
	gen := cohortFiles(t)
	again := cohortFiles(t)
	deterministic := map[string]bool{}
	for i := range gen {
		deterministic[gen[i].id] = bytes.Equal(gen[i].data, again[i].data)
	}

	// UNDE_COHORT_WRITE=1 (re)writes the frozen bytes and manifest; otherwise the
	// committed bytes are opened and bound to the manifest by SHA256.
	manPath := filepath.Join(cohortDir, "manifest.json")
	if os.Getenv("UNDE_COHORT_WRITE") == "1" {
		man := cohortManifest{Schema: "document-input-v1/manifest/1", Synthetic: true,
			Note: "Synthetic files, not customer evidence. Bytes are frozen as generated; generation is not claimed to be byte-deterministic (see report)."}
		for _, g := range gen {
			if err := os.WriteFile(filepath.Join(cohortDir, "files", g.name), g.data, 0o644); err != nil {
				t.Fatal(err)
			}
			man.Entries = append(man.Entries, cohortManifestEntry{ID: g.id, File: "files/" + g.name, Format: g.format, MIME: g.mime, SHA256: sha(g.data), Bytes: len(g.data), Generator: cohortGeneratorVersion, Synthetic: true})
		}
		b, _ := json.MarshalIndent(man, "", "  ")
		if err := os.WriteFile(manPath, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var man cohortManifest
	mb, err := os.ReadFile(manPath)
	if err != nil {
		t.Fatalf("manifest missing (run once with UNDE_COHORT_WRITE=1): %v", err)
	}
	if err := json.Unmarshal(mb, &man); err != nil {
		t.Fatal(err)
	}

	tools := map[string]string{"tesseract": toolLine("tesseract", "--version"), "pdftoppm": toolLine("pdftoppm", "-v"), "pdfinfo": toolLine("pdfinfo", "-v"), "go": runtime.Version()}
	nativeOK := true
	for _, bin := range []string{"tesseract", "pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(bin); err != nil {
			nativeOK = false
		}
	}
	var ocr extract.Preparer
	coverage := "REAL native OCR (tesseract/pdftoppm/pdfinfo via media.NewOCR)"
	var cov []string
	if nativeOK {
		o, err := media.NewOCR(media.Config{TempDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		ocr = o
	} else {
		coverage = "native tools MISSING here: PDF cases not run (coverage loss; the CI production-image gate remains required)"
		cov = append(cov, coverage)
	}

	byID := map[string]cohortLabel{}
	for _, l := range labels.Cases {
		byID[l.ID] = l
	}
	if len(byID) != len(gen) || len(man.Entries) != len(gen) {
		t.Fatalf("cohort incomplete: %d labels, %d generated, %d manifest", len(byID), len(gen), len(man.Entries))
	}

	var results []cohortResult
	for i, g := range gen {
		l, ok := byID[g.id]
		if !ok {
			t.Fatalf("no independent label for %s", g.id)
		}
		var frozen []byte
		var entry cohortManifestEntry
		for _, e := range man.Entries {
			if e.ID == g.id {
				entry = e
			}
		}
		frozen, err = os.ReadFile(filepath.Join(cohortDir, entry.File))
		if err != nil {
			t.Fatalf("frozen bytes for %s: %v", g.id, err)
		}
		if sha(frozen) != entry.SHA256 {
			t.Errorf("%s: frozen bytes do not match the manifest SHA256", g.id)
		}
		g.data = frozen
		var r cohortResult
		if g.format == "pdf" && ocr == nil {
			r = cohortResult{ID: g.id, Format: g.format, SHA256: sha(frozen), Bytes: len(frozen), Status: "NOT_RUN_COVERAGE_LOSS", Findings: []string{"native OCR tools missing; case not run"}, KnownRisk: l.KnownRisk}
		} else {
			r = runCohortCase(t, g, l, ocr, coverage)
		}
		if g.format == "pdf" && ocr != nil {
			prep, err := ocr.(*media.OCR).Prepare(t.Context(), []media.Input{{Info: mustCheck(t, frozen), Data: frozen}})
			if err != nil {
				r.Findings = append(r.Findings, "native OCR error: "+err.Error())
				r.Status = "FAIL"
				t.Errorf("%s: native OCR failed: %v", g.id, err)
			}
			for _, w := range l.MustRead {
				if !strings.Contains(prep.Text, w) {
					msg := fmt.Sprintf("native OCR did not read expected word %q", w)
					r.Findings = append(r.Findings, msg)
					r.Status = "FAIL"
					t.Errorf("%s: %s", g.id, msg)
				}
			}
			r.Info = append(r.Info, fmt.Sprintf("native OCR text length %d", len(prep.Text)))
		}
		r.Info = append(r.Info, fmt.Sprintf("regeneration byte-identical: %v (frozen bytes are authoritative)", deterministic[gen[i].id]))
		results = append(results, r)
	}

	dir := os.Getenv("UNDE_COHORT_REPORT_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var jl bytes.Buffer
	fails, noFind := 0, 0
	byFormat := map[string][2]int{}
	for _, r := range results {
		b, _ := json.Marshal(r)
		jl.Write(append(b, '\n'))
		c := byFormat[r.Format]
		if r.Status == "FAIL" || r.Status == "NOT_RUN_COVERAGE_LOSS" {
			fails++
			c[0]++
		} else {
			noFind++
			c[1]++
		}
		byFormat[r.Format] = c
	}
	summary := map[string]any{
		"schema": "document-input-v1/report/1", "base": "749b0de60ea9ef75c4b6fd87839e230f8e234ad8",
		"synthetic": true, "cases": len(results), "with_findings_or_not_run": fails, "no_findings_in_sample": noFind,
		"by_format_findings_vs_clean": byFormat, "tools": tools, "coverage_loss": cov,
		"statement": "Offline engineering report on a small synthetic sample. It does not establish document quality, model accuracy or utility; a recording fake provider proves only what was sent. Findings are unresolved product behaviour.",
	}
	sb, _ := json.MarshalIndent(summary, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "results.jsonl"), jl.Bytes(), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "summary.json"), sb, 0o600)
	t.Logf("report dir: %s", dir)
	t.Logf("summary: %s", sb)
	for _, r := range results {
		t.Logf("CASE %s [%s] %s", r.ID, r.Format, r.Status)
		for _, f := range r.Findings {
			t.Logf("   FINDING: %s", f)
		}
		for _, f := range r.Info {
			t.Logf("   info: %s", f)
		}
		t.Logf("   stages: %s", stringMustJSON(r.Stages))
	}
	// Report integrity only: never document quality.
	if len(results) != len(gen) {
		t.Fatalf("report incomplete: %d of %d", len(results), len(gen))
	}
}
