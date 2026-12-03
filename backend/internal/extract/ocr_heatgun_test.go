package extract_test

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/bom"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// #1199: the heat gun sample PDF is read by the real pdftoppm and tesseract.
// Its table wraps every row over two to five printed lines (part number, plant
// name, capability lists, long step texts), has a note block above the header
// and a header that wraps. The sample's CSV and XLSX give 17 rows (13 parts and
// 4 steps); the PDF must give the same 17 records, not one per printed line.

func heatgunOCR(t *testing.T) ([]extract.TableFact, string) {
	t.Helper()
	return heatgunOCRFile(t, "testdata/heatgun-bom-1199.pdf")
}

func heatgunOCRFile(t *testing.T, path string) ([]extract.TableFact, string) {
	t.Helper()
	for _, bin := range []string{"tesseract", "pdftoppm"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not installed here", bin)
		}
	}
	pdf, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := media.Check(pdf)
	if err != nil {
		t.Fatal(err)
	}
	o, err := media.NewOCR(media.Config{TempDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := o.Prepare(context.Background(), []media.Input{{Info: info, Data: pdf}})
	if err != nil {
		t.Fatal(err)
	}
	ts, status := extract.BuildTables(context.Background(), []extract.File{{Info: info, Data: pdf}}, prepared)
	return ts, status
}

func sampleRows(t *testing.T) [][]string {
	t.Helper()
	f, err := os.Open("testdata/heatgun-bom-1199.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := bom.ReadRows(f)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestHeatGunPDFTablesAreTypedNotRawFallback(t *testing.T) {
	ts, status := heatgunOCR(t)
	if status != "" || len(ts) != 2 {
		t.Fatalf("status %q, %d tables", status, len(ts))
	}
	for _, tb := range ts {
		if tb.Source != extract.TableOCR || len(tb.Reason) != 0 || (len(tb.Rows) == 1 && tb.Rows[0].Kind == extract.RowRaw) {
			t.Fatalf("page %d fell back to raw text: %v", tb.Part, tb.Reason)
		}
	}
}

// All ten columns of every record are compared with the sample. OCR reads some
// words with low confidence: those cells read "[unclear]" and are counted, never
// matched by guessing. A cell with no "[unclear]" in it must equal the sample's.
func TestHeatGunPDFGivesTheSameRecordsAsTheSample(t *testing.T) {
	ts, _ := heatgunOCR(t)
	set := extract.ReadOCRRecords(ts)
	got, want := set.Records, sampleRows(t)
	if len(got) != len(want) {
		t.Fatalf("PDF has %d records (header included), sample has %d", len(got), len(want))
	}
	for _, r := range set.Rejected {
		if r.Reason == extract.RejectRepeatedHeader {
			continue // the second page prints the header again
		}
		t.Errorf("a line was refused as a record: page %d row %d %s", r.Page, r.Row, r.Reason)
	}
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	exact := make([]int, len(want[0]))
	unclear := make([]int, len(want[0]))
	parts, steps := 0, 0
	for i := 1; i < len(want); i++ {
		if len(got[i]) != len(want[i]) {
			t.Fatalf("record %d has %d columns, want %d", i, len(got[i]), len(want[i]))
		}
		if strings.HasPrefix(want[i][1], "HG-") {
			parts++
		} else {
			steps++
		}
		for c := range want[i] {
			g, w := norm(got[i][c]), norm(want[i][c])
			if c == 1 {
				g, w = strings.ReplaceAll(g, " ", ""), strings.ReplaceAll(w, " ", "")
			}
			switch {
			case g == w:
				exact[c]++
			case strings.Contains(g, "[unclear]"):
				unclear[c]++
			default:
				t.Errorf("record %d column %q: read %q, want %q", i, want[0][c], g, w)
			}
		}
	}
	if parts != 13 || steps != 4 {
		t.Fatalf("sample shape changed: %d parts, %d steps", parts, steps)
	}
	for c := range exact {
		t.Logf("column %-18s exact %2d  unclear %2d  of %d", want[0][c], exact[c], unclear[c], len(want)-1)
	}
	for _, c := range []int{0, 1, 3, 4, 5} { // #1251: names must not fall back to part numbers
		if exact[c] != len(want)-1 {
			t.Errorf("column %q must read exactly in every record, got %d", want[0][c], exact[c])
		}
	}
}

// Legitimate multi-line rows stay one record: the step texts wrap over two to
// four lines and must come back whole, in order, without the part-number
// fragments ("10", "20") that sit on their lines.
func TestHeatGunPDFMultilineStepsStayOneRecordEach(t *testing.T) {
	ts, _ := heatgunOCR(t)
	got := extract.OCRRecords(ts)
	want := sampleRows(t)
	opRow := regexp.MustCompile(`^OP- ?\d+$`)
	n := 0
	for i := range got {
		if !opRow.MatchString(got[i][1]) {
			continue
		}
		n++
		if got[i][3] != want[i][3] {
			t.Errorf("step %q read %q, want %q", got[i][1], got[i][3], want[i][3])
		}
	}
	if n != 4 {
		t.Fatalf("%d step records, want 4", n)
	}
}

func TestOCRRecordsJoinsWrappedLinesAndDropsRepeatedHeader(t *testing.T) {
	r := func(cells ...string) extract.RowFact { return extract.RowFact{Cells: cells} }
	ts := []extract.TableFact{
		{File: 1, Part: 1, Source: extract.TableOCR, Rows: []extract.RowFact{
			{Kind: extract.RowText, Text: "note"},
			r("No", "Part", "Name"), r("", "no.", ""),
			r("1", "A-", "first"), r("", "1", "line two"),
			r("2", "B-2", "second"),
		}},
		{File: 1, Part: 2, Source: extract.TableOCR, Rows: []extract.RowFact{
			{Kind: extract.RowCarry, Cells: []string{"No", "Part no.", "Name"}},
			r("No", "Part", "Name"), r("", "no.", ""),
			r("3", "C-3", "third"), r("", "", "line two"), r("", "", "line three"),
		}},
	}
	got := extract.OCRRecords(ts)
	want := [][]string{{"No", "Part no.", "Name"}, {"1", "A- 1", "first line two"}, {"2", "B-2", "second"}, {"3", "C-3", "third line two line three"}}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if strings.Join(got[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("record %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func ocrRow(row int, cells ...string) extract.RowFact { return extract.RowFact{Row: row, Cells: cells} }

func ocrPage(file, part int, carry bool, rows ...extract.RowFact) extract.TableFact {
	t := extract.TableFact{File: file, Part: part, Source: extract.TableOCR}
	if carry {
		t.Rows = append(t.Rows, extract.RowFact{Kind: extract.RowCarry, Cells: []string{"No", "Part", "Name"}})
	}
	t.Rows = append(t.Rows, rows...)
	return t
}

func joined(rs [][]string) []string {
	var out []string
	for _, r := range rs {
		out = append(out, strings.Join(r, "|"))
	}
	return out
}

// An aligned first-column footer ("Page 2 of 3") has text only in the key
// column. It is not a row of the table and must not become a record.
func TestOCRRecordsFooterInKeyColumnIsRejectedNotARecord(t *testing.T) {
	set := extract.ReadOCRRecords([]extract.TableFact{ocrPage(1, 1, false,
		ocrRow(1, "No", "Part", "Name"), ocrRow(2, "1", "A-1", "first"), ocrRow(3, "Page 2 of 3", "", ""))})
	if got := joined(set.Records); len(got) != 2 || got[1] != "1|A-1|first" {
		t.Fatalf("records = %q", got)
	}
	if len(set.Rejected) != 1 || set.Rejected[0].Cells[0] != "Page 2 of 3" {
		t.Fatalf("the footer was not kept as rejected: %+v", set.Rejected)
	}
}

// A new table (another file, or a page that does not carry the header) never
// receives the wrapped lines of the table before it.
func TestOCRRecordsDoNotCrossTableOrFileBoundaries(t *testing.T) {
	set := extract.ReadOCRRecords([]extract.TableFact{
		ocrPage(1, 1, false, ocrRow(1, "No", "Part", "Name"), ocrRow(2, "1", "A-1", "first")),
		ocrPage(2, 1, false, ocrRow(1, "", "", "stray line")),
		ocrPage(2, 1, false, ocrRow(1, "Ref", "Item", "Desc"), ocrRow(2, "9", "Z", "other")),
	})
	for _, r := range set.Records {
		if strings.Contains(strings.Join(r, "|"), "stray") {
			t.Fatalf("a line of another table was joined to a record: %q", joined(set.Records))
		}
	}
	if len(set.Rejected) == 0 || set.Rejected[0].Cells[2] != "stray line" {
		t.Fatalf("the stray line was dropped silently: %+v", set.Rejected)
	}
	set = extract.ReadOCRRecords([]extract.TableFact{
		ocrPage(1, 1, false, ocrRow(1, "No", "Part", "Name"), ocrRow(2, "1", "A-1", "first")),
		{File: 2, Part: 1, Source: extract.TableOCR, Rows: []extract.RowFact{ocrRow(1, "No", "Part", "Name"), ocrRow(2, "5", "B-5", "second")}},
	})
	if got := joined(set.Records); len(got) != 2 {
		t.Fatalf("two files must not share one header: %q", got)
	}
}

// A line wider than its record keeps its extra cells.
func TestOCRRecordsKeepCellsOfAWiderContinuation(t *testing.T) {
	set := extract.ReadOCRRecords([]extract.TableFact{ocrPage(1, 1, false,
		ocrRow(1, "No", "Part"), ocrRow(2, "1", "A-1"), ocrRow(3, "", "", "extra"))})
	joinedAll := strings.Join(joined(set.Records), "#")
	if !strings.Contains(joinedAll, "extra") && !(len(set.Rejected) == 1 && set.Rejected[0].Cells[2] == "extra") {
		t.Fatalf("cell dropped silently: %q %+v", joinedAll, set.Rejected)
	}
}

// A repeated header with one unreadable word is still the repeated header.
func TestOCRRecordsRepeatedHeaderWithUnclearWordIsNotARecord(t *testing.T) {
	set := extract.ReadOCRRecords([]extract.TableFact{
		ocrPage(1, 1, false, ocrRow(1, "No", "Part", "Name"), ocrRow(2, "1", "A-1", "first")),
		ocrPage(1, 2, true, ocrRow(1, "No", "[unclear]", "Name"), ocrRow(2, "2", "B-2", "second")),
	})
	if got := joined(set.Records); len(got) != 3 || got[2] != "2|B-2|second" {
		t.Fatalf("records = %q", got)
	}
}

// #1318: the PDF users click on the site (frontend/public/samples) prints the
// HTS code above the table, so its table has the sample's first nine columns.
// Every cell of every record must read exactly: no "[unclear]" on the plant
// (a vertical cell border read as "—") or on group codes with underscores.
func TestPublicHeatGunSampleReadsEveryCellExactly(t *testing.T) {
	ts, status := heatgunOCRFile(t, "../../../frontend/public/samples/heatgun-bom.pdf")
	if status != "" {
		t.Fatalf("status %q", status)
	}
	if hts := extract.OCRNoteHTS(ts); hts != "8419.89.95" {
		t.Errorf("HTS code printed above the table read as %q (#1321)", hts)
	}
	got, want := extract.ReadOCRRecords(ts).Records, sampleRows(t)
	if len(got) != len(want) {
		t.Fatalf("PDF has %d records (header included), sample has %d", len(got), len(want))
	}
	if want[0][9] != "HTS code" || len(got[0]) != 9 {
		t.Fatalf("expected 9 table columns before the sample's HTS code, got %d: %q", len(got[0]), got[0])
	}
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	for i := 1; i < len(want); i++ {
		if len(got[i]) != 9 {
			t.Fatalf("record %d has %d columns, want 9", i, len(got[i]))
		}
		for c := 0; c < 9; c++ {
			g, w := norm(got[i][c]), norm(want[i][c])
			if c == 1 {
				g, w = strings.ReplaceAll(g, " ", ""), strings.ReplaceAll(w, " ", "")
			}
			if g != w {
				t.Errorf("record %d column %q: read %q, want %q", i, want[0][c], g, w)
			}
		}
	}
}
