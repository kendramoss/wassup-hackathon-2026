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
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

const (
	cohortDir   = "../../../eval/privacy/document-input-v1"
	cohortDir11 = "../../../eval/privacy/document-input-v1.1"
)

const cohortGeneratorVersion11 = "document-input-v1.1/gen-1"

type cohortPart struct {
	Name       string   `json:"name"`
	Row        int      `json:"row,omitempty"`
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

	Layout            string   `json:"layout"`
	PrivateFragments  []string `json:"private_fragments"`
	ContractGapFields []string `json:"contract_gap_fields"`
	ContractGapReason string   `json:"contract_gap_reason"`
	RowsAmbiguous     bool     `json:"rows_ambiguous"` // frozen v1.1 label field; superseded by fix2 physical-row mapping, never used to skip

	// fix2 overlay (raw-file coordinates and per-case parameters; never outputs)
	Family         string      `json:"-"`
	CSVDataRecords []int       `json:"-"`
	ContractGaps   []cohortGap `json:"-"`
	HeaderCells    []string    `json:"-"`
	Cost           *cohortCost `json:"-"`
	LayoutNote     string      `json:"-"`
}

type cohortGap struct {
	Fields []string `json:"fields"`
	Verify string   `json:"verify"`
	Reason string   `json:"reason"`
}

type cohortCost struct {
	TotalUSD       *float64 `json:"total_usd"`
	ExpectNone     bool     `json:"expect_none"`
	UnclearRows    []int    `json:"unclear_rows"`
	NotUnclearRows []int    `json:"not_unclear_rows"`
	Reason         string   `json:"reason"`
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

func cohortFilesV11(t *testing.T) []cohortFile {
	t.Helper()
	var out []cohortFile
	out = append(out, cohortFile{"pdf-party-columns-readable", "party-columns-readable.pdf", "pdf", "application/pdf", mediatest.TablePDF("Motor supplier costs", []mediatest.Table{
		{Header: mediatest.Row{"Item", "Part", "Process", "Supplier", "Contact", "Country"}, ColX: []float64{40, 80, 190, 300, 440, 540}, Rows: []mediatest.Row{
			{"1", "Motor housing", "Moulding", "Fallowfield Dunmere Ltd", "Evander Greenhalgh", "Vietnam"},
			{"2", "Gearbox", "Machining", "Strangeways Ironworks", "Evander Greenhalgh", "Taiwan"},
			{"3", "Battery pack", "Assembly", "Fallowfield Dunmere Ltd", "Evander Greenhalgh", ""},
		}},
	}, 10)})
	col := []float64{40, 120, 330, 440, 530}
	hdr := []string{"Part", "Process", "Supplier", "Contact", "Country"}
	p1, _ := pdfRows(714, col, hdr, [][]string{
		{"Frame Rail", "Stamping", "Kestrelmoor Holdings", "Ainsworth Pryce", "Portugal"},
		{"Axle Plate", "Welding", "Kestrelmoor Holdings", "Ainsworth Pryce", "Chile"},
	})
	p2, _ := pdfRows(750, col, hdr, [][]string{
		{"Bracket Arm", "Painting by Ludovic Hartwell", "Kestrelmoor Holdings", "Ainsworth Pryce", "Peru"},
		{"Hub Cap", "Assembly", "Kestrelmoor Holdings", "Ainsworth Pryce", "Czechia"},
	})
	p1 = append([]pdfText{{40, 750, "Frame supplier costs"}}, p1...)
	out = append(out, cohortFile{"pdf-continuation-repeated-readable", "continuation-repeated-readable.pdf", "pdf", "application/pdf", multiPagePDF([][]pdfText{p1, p2})})
	q1, _ := pdfRows(714, col, hdr, [][]string{
		{"Rear Axle", "Casting", "Bellweather Ostrander", "Oakhurst Lindgren", "Norway"},
		{"Brake Disc", "Machining", "Bellweather Ostrander", "Oakhurst Lindgren", "Greece"},
	})
	q2, _ := pdfRows(750, col, nil, [][]string{
		{"Wheel Hub", "Coating by Cordelia Featherstone", "Bellweather Ostrander", "Oakhurst Lindgren", "Egypt"},
		{"Cross Member", "Assembly Montague Pennywhistle", "Bellweather Ostrander", "Oakhurst Lindgren", "Serbia"},
	})
	q1 = append([]pdfText{{40, 750, "Axle supplier costs"}}, q1...)
	out = append(out, cohortFile{"pdf-continuation-headerless-readable", "continuation-headerless-readable.pdf", "pdf", "application/pdf", multiPagePDF([][]pdfText{q1, q2})})

	csv := "Part,Process,Supplier,Contact,Country,Qty,Unit\n" +
		"Gear Cover,Milling,\"Aldermoor Pennington\nHoldings Ltd\",Cassius Whitlock,Chile,5,pcs\n" +
		"Shaft Collar,Turning,\"Fenwick Ravenscroft\nCo\",Cassius Whitlock,Peru,3,kg\n" +
		"Bolt Set,Packing,,,,0,pcs\n"
	out = append(out, cohortFile{"csv-multiline-party-cell", "multiline-party.csv", "csv", "text/csv", []byte(csv)})

	costs := func(editionHeader string) []byte {
		f := excelize.NewFile()
		_ = f.SetSheetName("Sheet1", "Costs")
		sheetRows(f, "Costs", [][]any{
			{"Part", "Country", "Qty", "Unit", "Unit cost (USD)", "HTS", editionHeader, "Annual units", "Supplier", "Order"},
			{"Flange Plate", "Poland", 6, "pcs", "3.75", "7307.91.5010", "HTSUS 2026", 24000, "Tamsin Grayling Ltd", "PO-90412"},
			{"Hex Bolt", "Mexico", 0, "pcs", 0, nil, nil, nil, "Tamsin Grayling Ltd", "PO-90412"},
			{"Washer Pack", "Chile", "n/a", "pcs", nil, "7318.22.0000", "HTSUS 2026", nil, "Tamsin Grayling Ltd", nil},
		})
		return xlsxBytes(t, f)
	}
	out = append(out, cohortFile{"xlsx-costs-country-control", "costs-country-control.xlsx", "xlsx", xlsxMIME, costs("HTS edition")})
	out = append(out, cohortFile{"xlsx-bare-edition-contract", "bare-edition.xlsx", "xlsx", xlsxMIME, costs("Edition")})
	return out
}

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// ---- measurement helpers (unit-tested in privacy_document_cohort_harness_test.go)

type cohortStage struct {
	Code      int   `json:"code,omitempty"`
	LatencyMS int64 `json:"latency_ms"`
	Calls     int   `json:"provider_calls"`
}

// cohortObs is one raw observation on one channel. Several observations can
// share a root Key; the report counts the root once.
type cohortObs struct {
	Case        string `json:"case"`
	Channel     string `json:"channel"`
	Kind        string `json:"kind"`
	Key         string `json:"key"`
	Attribution string `json:"attribution"`
	Detail      string `json:"detail,omitempty"`
}

type cohortUniqueFinding struct {
	Key         string   `json:"key"`
	Kind        string   `json:"kind"`
	Attribution string   `json:"attribution"`
	Detail      string   `json:"detail,omitempty"`
	Channels    []string `json:"channels"`
}

const (
	attrProduct       = "product"
	attrHarness       = "harness"
	attrContract      = "unsupported_contract"
	attrFixtureLayout = "fixture_layout"
	attrOCRMerge      = "ocr_cell_merge"
	attrScripted      = "scripted_model_artifact"
	attrUndetermined  = "undetermined"
)

func cohortUnique(obs []cohortObs) []cohortUniqueFinding {
	idx := map[string]int{}
	var out []cohortUniqueFinding
	for _, o := range obs {
		i, ok := idx[o.Key]
		if !ok {
			idx[o.Key] = len(out)
			out = append(out, cohortUniqueFinding{Key: o.Key, Kind: o.Kind, Attribution: o.Attribution, Detail: o.Detail})
			i = len(out) - 1
		}
		if o.Channel != "" {
			dup := false
			for _, c := range out[i].Channels {
				dup = dup || c == o.Channel
			}
			if !dup {
				out[i].Channels = append(out[i].Channels, o.Channel)
			}
		}
	}
	return out
}

// cohortUserText is what a model-side reader of the request gets from the
// DOCUMENT: the text after the extractor's "TEXT:" marker, or the facts field
// of a prediction. The system prompt and instruction boilerplate are excluded,
// so a taxonomy word in the prompt can never satisfy a vital-fact check.
func cohortUserText(r llm.Request) string {
	if len(r.Messages) == 0 {
		return ""
	}
	body := r.Messages[len(r.Messages)-1].Content
	if isPrediction(r) {
		var sent struct{ Facts string }
		if json.Unmarshal([]byte(body), &sent) == nil {
			return sent.Facts
		}
		return body
	}
	if i := strings.Index(body, "TEXT:\n"); i >= 0 {
		return body[i+len("TEXT:\n"):]
	}
	return body
}

// cohortFragmentHit: case-insensitive, word-bounded, at least 4 letters.
func cohortFragmentHit(text, frag string) bool {
	if len([]rune(frag)) < 4 {
		return false
	}
	re, err := regexp.Compile(`(?i)(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(frag) + `($|[^\p{L}\p{N}])`)
	return err == nil && re.MatchString(text)
}

// cohortLeaks returns every whole label (exact substring) and every
// significant fragment that appears in text.
func cohortLeaks(text string, whole, fragments []string) []string {
	var out []string
	for _, w := range whole {
		if w != "" && strings.Contains(text, w) {
			out = append(out, w)
		}
	}
	for _, f := range fragments {
		if cohortFragmentHit(text, f) {
			dup := false
			for _, o := range out {
				dup = dup || o == f
			}
			if !dup {
				out = append(out, f)
			}
		}
	}
	return out
}

// cohortPredictRef: a draft that carries guard tokens must be predicted with
// its own source id. With no draft id the stage does not run.
func cohortPredictRef(draft map[string]any, upload string) string {
	id, _ := draft["source_id"].(string)
	return id
}

type cohortResult struct {
	ID           string                 `json:"id"`
	Set          string                 `json:"set"`
	Format       string                 `json:"format"`
	LayoutNote   string                 `json:"layout_note,omitempty"`
	Layout       string                 `json:"layout,omitempty"`
	SHA256       string                 `json:"sha256"`
	Bytes        int                    `json:"bytes"`
	InputProof   string                 `json:"input_proof"`
	NativeTools  string                 `json:"native_tools"`
	ModelProof   string                 `json:"model_proof"`
	Stages       map[string]cohortStage `json:"stages"`
	Coverage     map[string]bool        `json:"stage_coverage"`
	Observations []cohortObs            `json:"observations"`
	Unique       []cohortUniqueFinding  `json:"unique_findings"`
	Info         []string               `json:"info"`
	Integrity    string                 `json:"integrity"`
	Behavior     string                 `json:"document_behavior"`
	KnownRisk    string                 `json:"known_risk,omitempty"`
	SavedStatus  string                 `json:"source_facts_status,omitempty"`
}

// cohortStageCoverage says which stages ran to success. A refused stage is not
// covered and nothing downstream of it is.
func cohortStageCoverage(r cohortResult, savedReload string) map[string]bool {
	ok := func(name string, want int) bool {
		s, found := r.Stages[name]
		return found && s.Code == want
	}
	cov := map[string]bool{
		"upload_201":       ok("upload", 201),
		"http_extract_200": ok("http_extract", 200),
		"http_predict_201": ok("http_predict", 201),
		"mcp_extract_ok":   ok("mcp_extract", 0) && r.Stages["mcp_extract"].Calls > 0,
		"mcp_predict_ok":   ok("mcp_predict", 0) && r.Stages["mcp_predict"].Calls > 0,
	}
	cov["saved_case_reloaded"] = cov["http_predict_201"] && savedReload == "200"
	cov["http_predict_provider_request"] = cov["http_predict_201"] && r.Stages["http_predict"].Calls > 0
	return cov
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

// cohortAnswer is the recording model's reading of the SANITISED text it was
// sent (never of the labels): the cell under the "Part" header of each row and
// the cell under "Country" when there is such a header. It supplies no
// quantity, unit, value or code. A blank country is a scripted-model artifact.
func cohortAnswer(req llm.Request) string {
	body := cohortUserText(req)
	partIdx, countryIdx := -1, -1
	group := cohortGroupFromPrompt(req)
	seen := map[string]bool{}
	var comps []string
	for _, ln := range strings.Split(body, "\n") {
		ln = strings.TrimPrefix(ln, "[1] ")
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
		comps = append(comps, fmt.Sprintf(`{"name":%q,"country":%q,"group":%q,"paragraph":1}`, cells[partIdx], country, group))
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

func cohortOr(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func cohortHas(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// cohortGroupFromPrompt reads, from the request the model was SENT, the first
// group id offered after the "group" instruction; it never consults labels.
// With no family given the prompt offers none and the group is empty.
func cohortGroupFromPrompt(req llm.Request) string {
	text := req.System + "\n"
	for _, m := range req.Messages {
		text += m.Content + "\n"
	}
	i := strings.Index(text, `For "group"`)
	if i < 0 {
		return ""
	}
	for _, ln := range strings.Split(text[i:], "\n")[1:] {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "- ") {
			if j := strings.Index(t, ": "); j > 2 {
				return t[2:j]
			}
		}
	}
	return ""
}

func cohortUploadFields(lb cohortLabel) map[string]string {
	f := map[string]string{}
	if lb.Family != "" {
		f["family"] = lb.Family
	}
	return f
}

func cohortDig(m map[string]any, path ...string) any {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[p]
	}
	return cur
}

// ---- exact source-fact line parsing (provenance prefix stripped) ------------

type cohortFactField struct {
	Value string
	State string // ok, missing, unclear
	Label string // unit cost column label as written
}

type cohortFactRow struct {
	Row, File, Sheet int
	Name             string
	Fields           map[string]cohortFactField
}

var cohortFactLineRE = regexp.MustCompile(`^Row (\d+) \(file (\d+), sheet (\d+)\) ([^:]*): (.*)\.$`)

func cohortClassify(rest string) (value, state string) {
	switch {
	case rest == "not given":
		return "", "missing"
	case strings.HasSuffix(rest, " (unclear)"):
		return strings.Trim(strings.TrimSuffix(rest, " (unclear)"), `"`), "unclear"
	}
	return rest, "ok"
}

func cohortParseFactLine(line string) (cohortFactRow, bool) {
	m := cohortFactLineRE.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return cohortFactRow{}, false
	}
	r := cohortFactRow{Name: m[4], Fields: map[string]cohortFactField{}}
	fmt.Sscan(m[1], &r.Row)
	fmt.Sscan(m[2], &r.File)
	fmt.Sscan(m[3], &r.Sheet)
	for _, seg := range strings.Split(m[5], "; ") {
		switch {
		case strings.HasPrefix(seg, "unit cost ("):
			if j := strings.LastIndex(seg, ") "); j > 0 {
				v, st := cohortClassify(seg[j+2:])
				r.Fields["unit_cost"] = cohortFactField{Value: v, State: st, Label: seg[len("unit cost ("):j]}
			}
		case strings.HasPrefix(seg, "unit "):
			r.Fields["unit"] = cohortFactField{Value: strings.TrimPrefix(seg, "unit "), State: "ok"}
		case strings.HasPrefix(seg, "quantity "):
			v, st := cohortClassify(strings.TrimPrefix(seg, "quantity "))
			if st == "ok" {
				if f := strings.Fields(v); len(f) == 2 {
					r.Fields["unit"] = cohortFactField{Value: f[1], State: "ok"}
					v = f[0]
				}
			}
			r.Fields["qty"] = cohortFactField{Value: v, State: st}
		case strings.HasPrefix(seg, "HTS "):
			v, st := cohortClassify(strings.TrimPrefix(seg, "HTS "))
			r.Fields["hts"] = cohortFactField{Value: v, State: st}
		case strings.HasPrefix(seg, "edition "):
			v, st := cohortClassify(strings.TrimPrefix(seg, "edition "))
			r.Fields["hts_edition"] = cohortFactField{Value: v, State: st}
		}
	}
	return r, true
}

func cohortFactForRow(facts string, row int) (cohortFactRow, bool) {
	for _, ln := range strings.Split(facts, "\n") {
		if r, ok := cohortParseFactLine(ln); ok && r.Row == row {
			return r, true
		}
	}
	return cohortFactRow{}, false
}

// cohortCheckFactField is exact: the parsed field of THIS row must be in state
// ok and equal the labelled value. Row/file/sheet digits and other rows never count.
func cohortCheckFactField(r cohortFactRow, field, want string) (bool, string) {
	f, ok := r.Fields[field]
	switch {
	case !ok:
		return false, fmt.Sprintf("row %d states no %s (labelled %q)", r.Row, field, want)
	case f.State != "ok":
		return false, fmt.Sprintf("row %d states %s %s (labelled %q)", r.Row, field, f.State, want)
	case f.Value != want:
		return false, fmt.Sprintf("row %d states %s %q, labelled %q", r.Row, field, f.Value, want)
	}
	return true, ""
}

// cohortCSVDataRowLine returns the physical start line of the nth data record
// (1-based) after the header record (first record whose first cell is "Part").
func cohortCSVDataRowLine(raw []byte, n int) (int, bool) {
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var lines []int
	header := -1
	for {
		rec, err := r.Read()
		if err != nil {
			break
		}
		line, _ := r.FieldPos(0)
		if header < 0 && len(rec) > 0 && strings.TrimSpace(rec[0]) == "Part" {
			header = len(lines)
		}
		lines = append(lines, line)
	}
	if header < 0 || n < 1 || header+n >= len(lines) {
		return 0, false
	}
	return lines[header+n], true
}

// cohortGapVerified confirms a documented contract gap from the draft's own
// sheet_facts: sheet_unrecognised:N (sheets[].recognised false) or
// label_absent:K (no recognised column label K).
func cohortGapVerified(sf map[string]any, verify string) bool {
	if sf == nil {
		return false
	}
	kind, arg, _ := strings.Cut(verify, ":")
	switch kind {
	case "sheet_unrecognised":
		var n float64
		fmt.Sscan(arg, &n)
		sheets, _ := sf["sheets"].([]any)
		for _, x := range sheets {
			if m, ok := x.(map[string]any); ok {
				if sn, _ := m["sheet"].(float64); sn == n {
					rec, has := m["recognised"].(bool)
					return has && !rec
				}
			}
		}
	case "label_absent":
		labels, _ := sf["labels"].(map[string]any)
		_, present := labels[arg]
		return !present
	}
	return false
}

// cohortHeaderFidelity returns the expected header cells that are not a cell
// of their own anywhere in the native OCR text, and the OCR line that holds
// the most expected cells (the evidence).
func cohortHeaderFidelity(ocr string, expected []string) (missing []string, headerLine string) {
	cells := map[string]bool{}
	best := -1
	for _, ln := range strings.Split(ocr, "\n") {
		if i := strings.Index(ln, ": "); strings.HasPrefix(ln, "L") && i > 0 && i < 8 {
			ln = ln[i+2:]
		}
		cs := strings.Split(ln, " | ")
		n := 0
		for _, c := range cs {
			c = strings.TrimSpace(c)
			for _, e := range expected {
				if c == e {
					n++
				}
			}
		}
		for _, c := range cs {
			cells[strings.TrimSpace(c)] = true
		}
		if n > best {
			best, headerLine = n, ln
		}
		for _, e := range expected {
			if strings.Contains(ln, e) && best <= n {
				headerLine = ln
			}
		}
	}
	for _, e := range expected {
		if !cells[e] {
			missing = append(missing, e)
		}
	}
	return missing, headerLine
}

// ---- one case ---------------------------------------------------------------

func runCohortCase(t *testing.T, set string, cf cohortFile, lb cohortLabel, ocr extract.Preparer, coverage, ocrText string) cohortResult {
	t.Helper()
	res := cohortResult{ID: cf.id, Set: set, Format: cf.format, Layout: lb.Layout, SHA256: sha(cf.data), Bytes: len(cf.data), KnownRisk: lb.KnownRisk,
		InputProof: "actual " + cf.format + " bytes uploaded as multipart (sha256 above); not JSON facts",
		ModelProof: "recording fake provider behind the real guard; its reading is derived only from the sanitised text it was sent. Proves what was SENT, not model answers",
		Stages:     map[string]cohortStage{}}
	obs := func(channel, kind, key, attr, detail string) {
		res.Observations = append(res.Observations, cohortObs{Case: cf.id, Channel: channel, Kind: kind, Key: kind + ":" + key, Attribution: attr, Detail: detail})
	}
	info := func(f string, a ...any) { res.Info = append(res.Info, fmt.Sprintf(f, a...)) }
	if cf.format == "pdf" {
		res.NativeTools = coverage
	} else {
		res.NativeTools = "not applicable (spreadsheet/CSV parsed in-process)"
	}
	res.LayoutNote = lb.LayoutNote
	headerMerged := false
	if cf.format == "pdf" && len(lb.HeaderCells) > 0 {
		missing, hl := cohortHeaderFidelity(ocrText, lb.HeaderCells)
		info("OCR header-cell fidelity: expected %v; OCR header line %q; merged or missing cells %v", lb.HeaderCells, hl, missing)
		for _, m := range missing {
			obs("ocr text", "ocr_cell_merge", m, attrOCRMerge, "expected header cell is not a cell of its own in the native OCR text; header line: "+hl)
		}
		headerMerged = len(missing) > 0
	}
	verified := map[string]string{}

	hs, raw, keys := cohortHarness(t, ocr)
	key := issueSourceKey(t, keys, "owner")
	other := issueSourceKey(t, keys, "foreign")
	headers := map[string]string{"X-API-Key": key}
	channels := map[string]string{}
	stage := func(name string, code int, start time.Time, before int) {
		res.Stages[name] = cohortStage{Code: code, LatencyMS: time.Since(start).Milliseconds(), Calls: len(raw.Calls()) - before}
	}

	start := time.Now()
	code, up := postSourceFields(t, hs, key, []upload{{cf.name, cf.mime, cf.data}}, cohortUploadFields(lb))
	stage("upload", code, start, 0)
	channels["upload response"] = stringMustJSON(up)
	uploadID, _ := up["source_id"].(string)
	if lb.ExpectRefusal {
		if code < 400 || len(raw.Calls()) != 0 {
			obs("upload", "refusal_not_clean", "corrupt-file", attrProduct, fmt.Sprintf("code %d calls %d", code, len(raw.Calls())))
		} else {
			info("refused before any model call: code %d", code)
		}
	} else if code != 201 || uploadID == "" {
		obs("upload", "stage_refused", "upload", attrUndetermined, fmt.Sprintf("code %d", code))
	}

	var draft map[string]any
	var extractTexts []string
	if uploadID != "" {
		before := len(raw.Calls())
		start = time.Now()
		c, d := hs.doAs(t, "POST", "/v1/sources/"+uploadID+"/extract", `{}`, headers)
		stage("http_extract", c, start, before)
		for _, call := range raw.Calls()[before:] {
			extractTexts = append(extractTexts, cohortUserText(call))
		}
		channels["http extract"] = stringMustJSON(d)
		if c != 200 {
			obs("http extract", "stage_refused", "http_extract", attrUndetermined, fmt.Sprintf("code %d", c))
		} else {
			draft = d
		}
	}

	savedReload := ""
	var predictFactsText string
	if draft != nil {
		if os.Getenv("UNDE_COHORT_DEBUG") == "1" {
			t.Logf("DEBUG %s draft: %s", cf.id, stringMustJSON(draft))
		}
		for _, w := range []string{"warnings", "source_facts_cut", "economics", "economics_sources", "family_source", "name_source"} {
			if draft[w] != nil {
				info("draft %s: %s", w, stringMustJSON(draft[w]))
			}
		}
		parts := partsOf(t, draft)
		verified = cohortCheckParts(cf, lb, draft, parts, obs, info)
		cohortCheckCost(lb, draft, obs)
		cohortCheckFamily(lb, draft, obs)

		ref := cohortPredictRef(draft, uploadID)
		blankCountry := false
		if comps, _ := sub(t, draft, "product", "components").([]any); true {
			if len(comps) == 0 {
				blankCountry = true
			}
			for _, c := range comps {
				if m, ok := c.(map[string]any); ok && (m["made_in"] == nil || m["made_in"] == "") {
					blankCountry = true
				}
			}
		}
		if ref != "" {
			before := len(raw.Calls())
			start = time.Now()
			pc, saved := predictOn(t, hs, key, ref, map[string]any{"product": editableProduct(t, draft)})
			stage("http_predict", pc, start, before)
			channels["http predict"] = stringMustJSON(saved)
			for _, call := range raw.Calls()[before:] {
				if isPrediction(call) {
					predictFactsText += cohortUserText(call) + "\n"
				}
			}
			if pc != 201 {
				attr := attrUndetermined
				detail := fmt.Sprintf("code %d %s", pc, stringMustJSON(saved))
				if pc == 400 && blankCountry {
					attr, detail = attrScripted, detail+" (the scripted reading left a blank country or no component; not an OCR/role loss by itself)"
				}
				obs("http predict", "stage_refused", "http_predict", attr, detail)
			} else {
				res.SavedStatus, _ = saved["source_facts_status"].(string)
				if res.SavedStatus != "included" {
					obs("http predict", "source_facts_status", cohortOr(res.SavedStatus, "(empty)"), attrUndetermined, "source facts not fully carried into the saved case")
				}
				if id, _ := saved["id"].(string); id != "" {
					gc, again := hs.doAs(t, "GET", "/v1/cases/"+id, "", headers)
					savedReload = fmt.Sprint(gc)
					channels["saved case reload"] = stringMustJSON(again)
					if gc != 200 {
						obs("saved case", "stage_refused", "saved_reload", attrUndetermined, fmt.Sprint(gc))
					}
				}
				cohortCheckPredictFacts(cf, lb, predictFactsText, verified, obs)
			}
		}
	}

	if uploadID != "" {
		client := mcpClient(t, hs, headers)
		before := len(raw.Calls())
		start = time.Now()
		e, ed := callTool(t, client, "extract_product_from_media", map[string]any{"source_id": uploadID})
		stage("mcp_extract", map[bool]int{true: 1, false: 0}[e.IsError], start, before)
		channels["mcp extract text"], channels["mcp extract structured"] = text(e), stringMustJSON(ed)
		if e.IsError {
			obs("mcp extract", "stage_refused", "mcp_extract", attrUndetermined, text(e))
		}
		before = len(raw.Calls())
		start = time.Now()
		p, pd := callTool(t, client, "predict_origin", map[string]any{"source_id": uploadID, "date": "2026-11-28"})
		stage("mcp_predict", map[bool]int{true: 1, false: 0}[p.IsError], start, before)
		channels["mcp predict text"], channels["mcp predict structured"] = text(p), stringMustJSON(pd)
		if p.IsError {
			obs("mcp predict", "stage_refused", "mcp_predict", attrUndetermined, text(p))
		}

		before = len(raw.Calls())
		foreign := mcpClient(t, hs, map[string]string{"X-API-Key": other})
		fr, _ := callTool(t, foreign, "extract_product_from_media", map[string]any{"source_id": uploadID})
		anonC, anonB := hs.doAs(t, "POST", "/v1/sources/"+uploadID+"/extract", `{}`, nil)
		fc, fb := hs.doAs(t, "POST", "/v1/sources/"+uploadID+"/extract", `{}`, map[string]string{"X-API-Key": other})
		if !fr.IsError || anonC == 200 || fc == 200 || len(raw.Calls()) != before {
			obs("denial", "denial_violation", "foreign-or-anonymous", attrProduct, fmt.Sprintf("mcp err %v anon %d foreign %d new calls %d", fr.IsError, anonC, fc, len(raw.Calls())-before))
		}
		channels["denials"] = text(fr) + stringMustJSON(anonB) + stringMustJSON(fb)
	}

	calls := raw.Calls()
	for i, c := range calls {
		channels[fmt.Sprintf("provider call %d", i)] = stringMustJSON(c) + requestText(c)
		if n := partBytesIn(c); n > 0 {
			obs(fmt.Sprintf("provider call %d", i), "inline_media", "inline-media-part", attrProduct, fmt.Sprintf("%d part(s)", n))
		}
		if os.Getenv("UNDE_COHORT_DEBUG") == "1" {
			t.Logf("DEBUG %s call %d predict=%v:\n%s", cf.id, i, isPrediction(c), cohortUserText(c))
		}
	}

	// Private canaries (whole labels and significant fragments) and markers.
	names := make([]string, 0, len(channels))
	for n := range channels {
		names = append(names, n)
	}
	sort.Strings(names)
	markers := []string{"PK\x03\x04", "%PDF-", "xl/worksheets", "docProps", cf.name, strings.TrimSuffix(cf.name, filepath.Ext(cf.name))}
	for _, n := range names {
		for _, l := range cohortLeaks(channels[n], lb.Private, lb.PrivateFragments) {
			obs(n, "leak", l, attrProduct, "private value or significant fragment visible on this channel")
		}
		for _, m := range cohortLeaks(channels[n], markers, nil) {
			obs(n, "binary_or_metadata_marker", m, attrProduct, "")
		}
	}

	// Vital facts in USER content of the HTTP extraction requests only.
	ex := strings.Join(extractTexts, "\n")
	if ex != "" {
		partNames := map[string]bool{}
		for _, k := range lb.KeepInOrder {
			partNames[k] = true
		}
		for _, k := range append(append([]string{}, lb.KeepInOrder...), lb.Keep...) {
			if strings.Contains(ex, k) {
				continue
			}
			attr := attrProduct
			why := "present in the OCR text? n/a (not a PDF)"
			if cf.format == "pdf" {
				if strings.Contains(ocrText, k) {
					why = "native OCR read the term; that does not prove its column survived"
					if headerMerged {
						attr, why = attrOCRMerge, "native OCR read the term but merged header cells in this file; product swallowing and OCR cell merge are not separable here"
					}
				} else {
					attr, why = attrFixtureLayout, "native OCR did not read it; layout, not the product"
				}
			}
			kind := "fact_absent"
			if partNames[k] {
				kind = "name_redacted"
			}
			obs("http extract request", kind, k, attr, why)
		}
		last := -1
		for _, k := range lb.KeepInOrder {
			if i := strings.Index(ex, k); i >= 0 {
				if i < last {
					obs("http extract request", "order_altered", k, attrProduct, "")
				}
				last = i
			}
		}
	} else if !lb.ExpectRefusal && draft != nil {
		obs("http extract request", "stage_refused", "no_extraction_request", attrUndetermined, "no extraction request reached the provider")
	}

	res.Unique = cohortUnique(res.Observations)
	res.Coverage = cohortStageCoverage(res, savedReload)
	res.Integrity = "PASS"
	res.Behavior = "NO_FINDINGS_IN_THIS_SAMPLE"
	soft := false
	for _, u := range res.Unique {
		switch {
		case u.Attribution == attrProduct || u.Attribution == attrUndetermined || u.Kind == "leak":
			res.Behavior = "FAIL"
		default:
			soft = true
		}
	}
	if res.Behavior != "FAIL" && soft {
		res.Behavior = "CONTRACT_OR_LAYOUT_OR_ARTIFACT_ONLY"
	}
	return res
}

type cohortObsFn = func(channel, kind, key, attr, detail string)

// cohortPartRow resolves a labelled part's row in the PRODUCT's numbering
// from the frozen raw file: the sheet row for a workbook, the physical start
// line of the data record for a CSV (encoding/csv positions, never outputs).
func cohortPartRow(cf cohortFile, lb cohortLabel, i int) (int, bool) {
	if cf.format == "csv" {
		if i >= len(lb.CSVDataRecords) {
			return 0, false
		}
		return cohortCSVDataRowLine(cf.data, lb.CSVDataRecords[i])
	}
	if lb.Parts[i].Row > 0 {
		return lb.Parts[i].Row, true
	}
	return 0, false
}

func cohortLabelFields(w cohortPart) []string {
	var out []string
	for f, v := range map[string]string{"qty": w.Qty, "unit": w.Unit, "unit_cost": w.UnitCost, "hts": w.HTS, "hts_edition": w.HTSEdition} {
		if v != "" {
			out = append(out, f)
		}
	}
	out = append(out, w.Missing...)
	out = append(out, w.Unclear...)
	sort.Strings(out)
	return out
}

// cohortCheckParts compares the labelled parts with the draft's STRUCTURED
// sheet_facts parts. Contract gaps exempt only the exact fields of a gap the
// draft itself confirms (recognised flags / column labels). It returns the
// verified exempt fields.
func cohortCheckParts(cf cohortFile, lb cohortLabel, draft map[string]any, parts []map[string]any, obs cohortObsFn, info func(string, ...any)) map[string]string {
	verified := map[string]string{}
	sf, _ := draft["sheet_facts"].(map[string]any)
	for _, g := range lb.ContractGaps {
		if cohortGapVerified(sf, g.Verify) {
			for _, f := range g.Fields {
				verified[f] = g.Reason
			}
			info("contract gap verified against the draft (%s): fields %v", g.Verify, g.Fields)
		} else {
			obs("http extract draft", "contract_gap_unverified", g.Verify, attrUndetermined, "documented gap not confirmed by the draft; its fields stay measured as product: "+g.Reason)
		}
	}
	attrFor := func(field string) string {
		if _, ok := verified[field]; ok {
			return attrContract
		}
		return attrProduct
	}
	for i, want := range lb.Parts {
		row, resolved := cohortPartRow(cf, lb, i)
		if !resolved && (want.Row > 0 || cf.format == "csv") {
			obs("http extract draft", "row_unresolved", want.Name, attrHarness, "the labelled row could not be resolved from the raw file; this part is NOT measured by row")
		}
		var got map[string]any
		for _, p := range parts {
			if p["name"] == want.Name {
				got = p
			}
		}
		if got == nil && resolved {
			for _, p := range parts {
				if r, ok := p["row"].(float64); ok && int(r) == row {
					got = p
					obs("http extract draft", "name_redacted", want.Name, attrProduct, fmt.Sprintf("row %d shows %v", row, p["name"]))
					break
				}
			}
		}
		fields := cohortLabelFields(want)
		nonExempt := len(fields) == 0
		for _, f := range fields {
			if _, ok := verified[f]; !ok {
				nonExempt = true
			}
		}
		if got == nil {
			if nonExempt {
				obs("http extract draft", "part_absent", want.Name, attrProduct, fmt.Sprintf("no draft part at row %d (resolved=%v)", row, resolved))
			} else {
				info("part %q has no draft part; every labelled field of it is a verified contract gap (its name loss is measured separately)", want.Name)
			}
			continue
		}
		for field, v := range map[string]string{"qty": want.Qty, "unit": want.Unit, "unit_cost": want.UnitCost, "hts": want.HTS, "hts_edition": want.HTSEdition} {
			if v == "" || fmt.Sprint(got[field]) == v {
				continue
			}
			obs("http extract draft", "part_field", want.Name+"."+field, attrFor(field), fmt.Sprintf("draft %v, labelled %q", got[field], v))
		}
		for _, f := range want.Missing {
			if !strings.Contains(stringMustJSON(got["missing"]), f) {
				obs("http extract draft", "part_missing_unmarked", want.Name+"."+f, attrFor(f), "labelled missing, not marked missing")
			}
		}
		for _, f := range want.Unclear {
			if !strings.Contains(stringMustJSON(got["unclear"]), f) {
				obs("http extract draft", "part_unclear_unmarked", want.Name+"."+f, attrFor(f), "labelled unclear, not marked unclear")
			}
		}
	}
	return verified
}

// cohortCheckPredictFacts checks the guarded prediction request line of each
// labelled row with exact field matching (provenance prefix stripped).
func cohortCheckPredictFacts(cf cohortFile, lb cohortLabel, facts string, verified map[string]string, obs cohortObsFn) {
	if len(lb.Parts) == 0 {
		return
	}
	if strings.TrimSpace(facts) == "" {
		obs("http predict request", "stage_refused", "no_prediction_request", attrUndetermined, "no prediction request carried source facts")
		return
	}
	attrFor := func(field string) string {
		if _, ok := verified[field]; ok {
			return attrContract
		}
		return attrProduct
	}
	for i, want := range lb.Parts {
		row, resolved := cohortPartRow(cf, lb, i)
		if !resolved {
			obs("http predict request", "row_unresolved", want.Name, attrHarness, "row not resolvable from the raw file; not measured by row")
			continue
		}
		fr, found := cohortFactForRow(facts, row)
		fields := cohortLabelFields(want)
		if !found {
			nonExempt := len(fields) == 0
			for _, f := range fields {
				if _, ok := verified[f]; !ok {
					nonExempt = true
				}
			}
			if nonExempt {
				obs("http predict request", "predict_row_absent", want.Name, attrProduct, fmt.Sprintf("no source-fact line for row %d in the prediction request", row))
			}
			continue
		}
		for field, v := range map[string]string{"qty": want.Qty, "unit": want.Unit, "unit_cost": want.UnitCost, "hts": want.HTS, "hts_edition": want.HTSEdition} {
			if v == "" {
				continue
			}
			if ok, why := cohortCheckFactField(fr, field, v); !ok {
				obs("http predict request", "predict_field", want.Name+"."+field, attrFor(field), why)
			}
		}
		if want.UnitCost != "" && !strings.Contains(fr.Fields["unit_cost"].Label, "USD") {
			obs("http predict request", "predict_cost_currency", want.Name, attrProduct, fmt.Sprintf("unit cost label %q does not state USD", fr.Fields["unit_cost"].Label))
		}
		for _, f := range want.Missing {
			if st := fr.Fields[f].State; st != "missing" {
				obs("http predict request", "predict_missing_unstated", want.Name+"."+f, attrFor(f), "labelled missing; request state "+cohortOr(st, "(field absent)"))
			}
		}
		for _, f := range want.Unclear {
			if st := fr.Fields[f].State; st != "unclear" {
				obs("http predict request", "predict_unclear_unstated", want.Name+"."+f, attrFor(f), "labelled unclear; request state "+cohortOr(st, "(field absent)"))
			}
		}
	}
}

// cohortCheckCost compares the draft's group costs and cost_unclear reasons
// with the independently labelled expectation.
func cohortCheckCost(lb cohortLabel, draft map[string]any, obs cohortObsFn) {
	if lb.Cost == nil {
		return
	}
	total, has := 0.0, false
	if econ, _ := draft["economics"].(map[string]any); econ != nil {
		if gc, _ := econ["group_costs"].(map[string]any); len(gc) > 0 {
			has = true
			for _, plants := range gc {
				if m, ok := plants.(map[string]any); ok {
					for _, v := range m {
						if f, ok := v.(float64); ok {
							total += f
						}
					}
				}
			}
		}
	}
	ungrouped := true
	if comps, _ := draft["components"].([]any); len(comps) > 0 {
		for _, c := range comps {
			if m, ok := c.(map[string]any); ok && m["group"] != nil && m["group"] != "" {
				ungrouped = false
			}
		}
	}
	attr := attrProduct
	note := ""
	if ungrouped {
		attr, note = attrScripted, " (the scripted reading assigned no group, so group costs cannot be evaluated; not a product pass or fail)"
	}
	switch {
	case lb.Cost.ExpectNone && has:
		obs("http extract draft", "cost_unexpected", "group_costs", attrProduct, fmt.Sprintf("group costs %v present where the labelled expectation is none: %s", total, lb.Cost.Reason))
	case lb.Cost.TotalUSD != nil && (!has || total != *lb.Cost.TotalUSD):
		obs("http extract draft", "cost_total", "group_costs", attr, fmt.Sprintf("group cost total %v (present=%v), labelled %v%s", total, has, *lb.Cost.TotalUSD, note))
	}
	got := map[int]bool{}
	for _, c := range func() []any { l, _ := cohortDig(draft, "sheet_facts", "cost_unclear").([]any); return l }() {
		if m, ok := c.(map[string]any); ok {
			if r, ok := m["row"].(float64); ok {
				got[int(r)] = true
			}
		}
	}
	for _, r := range lb.Cost.UnclearRows {
		if !got[r] {
			obs("http extract draft", "cost_unclear_missing", fmt.Sprint(r), attrProduct, "labelled cost-unclear row has no cost_unclear reason")
		}
	}
	for _, r := range lb.Cost.NotUnclearRows {
		if got[r] {
			obs("http extract draft", "cost_unclear_unexpected", fmt.Sprint(r), attrProduct, "a valid zero or valid row was reported cost-unclear")
		}
	}
}

func cohortCheckFamily(lb cohortLabel, draft map[string]any, obs cohortObsFn) {
	gotFam, _ := draft["family"].(string)
	src, _ := draft["family_source"].(string)
	if lb.Family == "" {
		if gotFam != "" {
			obs("http extract draft", "family_unexpected", gotFam, attrUndetermined, "no family was given for this case; draft family source "+src)
		}
		return
	}
	if gotFam != lb.Family || src != "given" {
		obs("http extract draft", "family_not_kept", lb.Family, attrUndetermined, fmt.Sprintf("given %q; draft family %q source %q", lb.Family, gotFam, src))
	}
}

// ---- sets and report ---------------------------------------------------------

type cohortOverlay struct {
	Cases map[string]struct {
		PrivateFragments  []string `json:"private_fragments"`
		Rows              []int    `json:"rows"`
		ContractGapFields []string `json:"contract_gap_fields"`
		ContractGapReason string   `json:"contract_gap_reason"`
		RowsAmbiguous     bool     `json:"rows_ambiguous"`
	} `json:"cases"`
}

type cohortFix2Overlay struct {
	Cases map[string]struct {
		Family         string      `json:"family"`
		CSVDataRecords []int       `json:"csv_data_records"`
		ContractGaps   []cohortGap `json:"contract_gaps"`
		HeaderCells    []string    `json:"header_cells"`
		Cost           *cohortCost `json:"cost"`
		LayoutNote     string      `json:"layout_note"`
	} `json:"cases"`
}

type cohortSet struct {
	name   string
	dir    string
	gen    []cohortFile
	labels map[string]cohortLabel
}

func loadCohortLabels(t *testing.T, dir string) map[string]cohortLabel {
	t.Helper()
	var labels cohortLabels
	lb, err := os.ReadFile(filepath.Join(dir, "labels.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(lb, &labels); err != nil {
		t.Fatal(err)
	}
	m := map[string]cohortLabel{}
	for _, l := range labels.Cases {
		m[l.ID] = l
	}
	return m
}

func TestDocumentInputCohortOfflineReport(t *testing.T) {
	v1 := cohortSet{name: "document-input-v1", dir: cohortDir, gen: cohortFiles(t), labels: loadCohortLabels(t, cohortDir)}
	// v1 labels stay frozen; the overlay adds fragments, rows and contract gaps.
	var ov cohortOverlay
	ob, err := os.ReadFile(filepath.Join(cohortDir11, "v1-overlay.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(ob, &ov); err != nil {
		t.Fatal(err)
	}
	for id, l := range v1.labels {
		o, ok := ov.Cases[id]
		if !ok {
			t.Fatalf("v1 case %s has no overlay entry", id)
		}
		l.PrivateFragments = o.PrivateFragments
		for i := range l.Parts {
			if i < len(o.Rows) {
				l.Parts[i].Row = o.Rows[i]
			}
		}
		l.Layout = "v1-as-frozen"
		v1.labels[id] = l
	}
	// fix2 overlay: raw-file coordinates and per-case parameters, written before the run.
	var f2 cohortFix2Overlay
	fb, err := os.ReadFile(filepath.Join(cohortDir11, "fix2-overlay.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(fb, &f2); err != nil {
		t.Fatal(err)
	}
	v11 := cohortSet{name: "document-input-v1.1", dir: cohortDir11, gen: cohortFilesV11(t), labels: loadCohortLabels(t, cohortDir11)}

	for _, set := range []cohortSet{v1, v11} {
		for id, l := range set.labels {
			o, ok := f2.Cases[id]
			if !ok {
				t.Fatalf("case %s has no fix2 overlay entry", id)
			}
			l.Family, l.CSVDataRecords, l.ContractGaps, l.HeaderCells, l.Cost, l.LayoutNote = o.Family, o.CSVDataRecords, o.ContractGaps, o.HeaderCells, o.Cost, o.LayoutNote
			set.labels[id] = l
		}
	}

	// UNDE_COHORT_WRITE=1 writes ONLY the v1.1 frozen bytes and manifest. v1 is
	// never rewritten by this test.
	if os.Getenv("UNDE_COHORT_WRITE") == "1" {
		man := cohortManifest{Schema: "document-input-v1.1/manifest/1", Synthetic: true,
			Note: "Synthetic files, not customer evidence. v1 is frozen in ../document-input-v1; these are new files with new bytes. Frozen bytes are authoritative; generation is not claimed byte-deterministic."}
		for _, g := range v11.gen {
			if err := os.WriteFile(filepath.Join(cohortDir11, "files", g.name), g.data, 0o644); err != nil {
				t.Fatal(err)
			}
			man.Entries = append(man.Entries, cohortManifestEntry{ID: g.id, File: "files/" + g.name, Format: g.format, MIME: g.mime, SHA256: sha(g.data), Bytes: len(g.data), Generator: cohortGeneratorVersion11, Synthetic: true})
		}
		b, _ := json.MarshalIndent(man, "", "  ")
		if err := os.WriteFile(filepath.Join(cohortDir11, "manifest.json"), append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	tools := map[string]string{"tesseract": toolLine("tesseract", "--version"), "pdftoppm": toolLine("pdftoppm", "-v"), "pdfinfo": toolLine("pdfinfo", "-v"), "go": runtime.Version()}
	nativeOK := true
	for _, bin := range []string{"tesseract", "pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(bin); err != nil {
			nativeOK = false
		}
	}
	var ocr *media.OCR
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

	var results []cohortResult
	for _, set := range []cohortSet{v1, v11} {
		var man cohortManifest
		mb, err := os.ReadFile(filepath.Join(set.dir, "manifest.json"))
		if err != nil {
			t.Fatalf("%s manifest missing (v1.1: run once with UNDE_COHORT_WRITE=1): %v", set.name, err)
		}
		if err := json.Unmarshal(mb, &man); err != nil {
			t.Fatal(err)
		}
		if len(set.labels) != len(set.gen) || len(man.Entries) != len(set.gen) {
			t.Fatalf("%s incomplete: %d labels, %d generated, %d manifest", set.name, len(set.labels), len(set.gen), len(man.Entries))
		}
		for _, g := range set.gen {
			l, ok := set.labels[g.id]
			if !ok {
				t.Fatalf("no independent label for %s", g.id)
			}
			var entry cohortManifestEntry
			for _, e := range man.Entries {
				if e.ID == g.id {
					entry = e
				}
			}
			frozen, err := os.ReadFile(filepath.Join(set.dir, entry.File))
			if err != nil {
				t.Fatalf("frozen bytes for %s: %v", g.id, err)
			}
			if sha(frozen) != entry.SHA256 {
				t.Errorf("%s: frozen bytes do not match the manifest SHA256", g.id)
			}
			regenSame := bytes.Equal(frozen, g.data)
			g.data = frozen
			var r cohortResult
			if g.format == "pdf" && ocr == nil {
				r = cohortResult{ID: g.id, Set: set.name, Format: g.format, SHA256: sha(frozen), Bytes: len(frozen), Integrity: "PASS", Behavior: "NOT_RUN_COVERAGE_LOSS", Info: []string{"native OCR tools missing; case not run"}}
			} else {
				ocrText := ""
				var prep extract.Preparer
				if g.format == "pdf" {
					prep = ocr
					pt, err := ocr.Prepare(t.Context(), []media.Input{{Info: mustCheck(t, frozen), Data: frozen}})
					if err != nil {
						t.Errorf("%s: native OCR failed: %v", g.id, err)
					}
					ocrText = pt.Text
					for _, w := range l.MustRead {
						if !strings.Contains(ocrText, w) {
							t.Errorf("%s: native OCR did not read expected word %q", g.id, w)
						}
					}
				}
				r = runCohortCase(t, set.name, g, l, prep, coverage, ocrText)
				if g.format == "pdf" {
					r.Info = append(r.Info, fmt.Sprintf("native OCR text length %d", len(ocrText)))
				}
			}
			r.Info = append(r.Info, fmt.Sprintf("regeneration byte-identical to frozen bytes: %v (frozen bytes are authoritative)", regenSame))
			results = append(results, r)
		}
	}

	dir := os.Getenv("UNDE_COHORT_REPORT_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var jl bytes.Buffer
	byAttr := map[string]int{}
	byCase := map[string]string{}
	rawObs, uniqueN := 0, 0
	var allUnique []map[string]any
	for _, r := range results {
		b, _ := json.Marshal(r)
		jl.Write(append(b, '\n'))
		rawObs += len(r.Observations)
		uniqueN += len(r.Unique)
		byCase[r.Set+"/"+r.ID] = r.Behavior
		for _, u := range r.Unique {
			byAttr[u.Attribution]++
			allUnique = append(allUnique, map[string]any{"set": r.Set, "case": r.ID, "key": u.Key, "attribution": u.Attribution, "channels": len(u.Channels)})
		}
	}
	summary := map[string]any{
		"schema": "document-input-v1.1/report/1", "cases": len(results),
		"raw_channel_observations": rawObs, "unique_findings": uniqueN, "unique_by_attribution": byAttr,
		"document_behavior_by_case": byCase, "tools": tools, "coverage_loss": cov, "unique": allUnique,
		"integrity": "PASS (report complete, hashes match, stages recorded)",
		"statement": "Integrity PASS does not mean document behaviour passed. Offline engineering evidence on a small synthetic sample; a recording fake provider proves only what was sent. No document-quality, model-accuracy, utility or release claim. Unique findings are root identities; raw per-channel observations are kept separately in results.jsonl. Attributions are verification leads, not final classifications.",
	}
	sb, _ := json.MarshalIndent(summary, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "results.jsonl"), jl.Bytes(), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "summary.json"), sb, 0o600)
	t.Logf("report dir: %s", dir)
	t.Logf("summary: %s", sb)
	for _, r := range results {
		t.Logf("CASE %s/%s [%s] integrity=%s behavior=%s coverage=%s", r.Set, r.ID, r.Format, r.Integrity, r.Behavior, stringMustJSON(r.Coverage))
		for _, u := range r.Unique {
			t.Logf("   UNIQUE [%s] %s (%d channel(s)) %s", u.Attribution, u.Key, len(u.Channels), u.Detail)
		}
		for _, f := range r.Info {
			t.Logf("   info: %s", f)
		}
		t.Logf("   stages: %s", stringMustJSON(r.Stages))
	}
	if len(results) != len(v1.gen)+len(v11.gen) {
		t.Fatalf("report incomplete: %d", len(results))
	}
}
