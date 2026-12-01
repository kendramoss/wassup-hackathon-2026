package extract

import (
	"context"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// A CSV record whose quoted cell spans lines is one typed row: the cell keeps
// its newline, the record keeps its physical start line, and the file never
// falls back to untyped text.
func TestBuildTablesReadsMultiLineCSVCellsAsOneTypedRowPerRecord(t *testing.T) {
	src := "Pump cover BOM\n\n\nPart,Process,Partner,Liaison,Country\n" +
		"Pump Cover,\"Injection moulding,\nthen deburring\",Ashgrove Pellworth Ltd,Lucinda Marchbanks,Italy\n" +
		"Impeller,Machining,\"Thistlewood \"\"Barnaby\"\" | Co\",Barnaby Thistlewood,Japan\n" +
		"Seal Kit,Assembly,,,\n"
	f := csvFile(src)
	prep, err := (&Extractor{}).prepareMixed(context.Background(), []File{f})
	if err != nil {
		t.Fatal(err)
	}
	ts, status := BuildTables(context.Background(), []File{f}, prep)
	if status != "" || len(ts) != 1 || ts[0].Source != TableSheet {
		t.Fatalf("status %q, tables %d", status, len(ts))
	}
	var data []RowFact
	for _, r := range ts[0].Rows {
		if r.Kind == RowRaw {
			t.Fatal("a multi-line CSV cell fell back to raw text")
		}
		if r.Kind == RowData {
			data = append(data, r)
		}
	}
	// title row, header, three records: one typed row each.
	if len(data) != 5 {
		t.Fatalf("typed rows %d, want 5", len(data))
	}
	want := []int{1, 4, 5, 7, 8}
	for i, r := range data {
		if r.Row != want[i] {
			t.Errorf("row %d starts on line %d, want %d", i, r.Row, want[i])
		}
	}
	if got := data[2].Cells[1]; got != "Injection moulding,\nthen deburring" {
		t.Errorf("multi-line cell = %q", got)
	}
	if got := data[3].Cells[2]; got != "Thistlewood \"Barnaby\" | Co" {
		t.Errorf("quoted cell = %q", got)
	}
	if got := RenderTables(ts); strings.Count(got, "\nL") != 5 || strings.Contains(got, "Injection moulding,\n") {
		t.Errorf("a cell newline must stay inside its row line:\n%s", got)
	}
}

// A page that repeats the header row of the table it continues is covered
// like any other page: the repeated header is one typed row of the same
// table, and nothing forces the file back to raw text.
func TestOCRUnitsCoversARepeatedHeaderRowOnAContinuationPage(t *testing.T) {
	const text = "=== FILE 1 PAGE 1 ===\nL1: Frame costs\nL2: Part | Process | Supplier | Contact | Country\nL3: Frame Rail | Stamping | Kestrelmoor Holdings | Ainsworth Pryce | Portugal\n" +
		"=== FILE 1 PAGE 2 ===\nL1: Part | Process | Supplier | Contact | Country\nL2: Bracket Arm | Painting | Kestrelmoor Holdings | Ainsworth Pryce | Peru\n"
	hdr := func(line int) []media.TCell {
		return []media.TCell{tcell(0, line, "Part"), tcell(1, line, "Process"), tcell(2, line, "Supplier"), tcell(3, line, "Contact"), tcell(4, line, "Country")}
	}
	tables := []media.TableProv{
		{File: 1, Page: 1, Bands: bands("Part", "Process", "Supplier", "Contact", "Country"), Rows: 3, Lines: [][]media.TCell{
			hdr(2), {tcell(0, 3, "Frame Rail"), tcell(1, 3, "Stamping"), tcell(2, 3, "Kestrelmoor Holdings"), tcell(3, 3, "Ainsworth Pryce"), tcell(4, 3, "Portugal")},
		}},
		{File: 1, Page: 2, Continued: true, Bands: bands("", "", "", "", ""), Rows: 2, Lines: [][]media.TCell{
			hdr(1), {tcell(0, 2, "Bracket Arm"), tcell(1, 2, "Painting"), tcell(2, 2, "Kestrelmoor Holdings"), tcell(3, 2, "Ainsworth Pryce"), tcell(4, 2, "Peru")},
		}},
	}
	ts, status := BuildTables(context.Background(), []File{{Info: media.Info{MIMEType: "application/pdf"}}}, media.Prepared{Text: text, Tables: tables})
	if status != "" || len(ts) != 2 {
		t.Fatalf("status %q, units %d", status, len(ts))
	}
	for _, u := range ts {
		for _, r := range u.Rows {
			if r.Kind == RowRaw {
				t.Fatal("a repeated header forced the raw fallback")
			}
		}
	}
	p2 := ts[1].Rows
	if p2[0].Kind != RowCarry || len(p2) != 3 || p2[1].Kind != RowData || p2[1].Cells[2] != "Supplier" || p2[2].Cells[2] != "Kestrelmoor Holdings" {
		t.Fatalf("page two rows: %+v", p2)
	}
}

// A page whose header repeats but whose geometry is not anchored (a cell that
// crosses a column) is still not read as columns: the whole file keeps its
// raw text, so the repeated header never loosens the geometry checks.
func TestOCRUnitsRepeatedHeaderDoesNotRescueAnUnanchoredPage(t *testing.T) {
	const text = "=== FILE 1 PAGE 1 ===\nL1: Part | Process | Supplier\nL2: Frame Rail | Stamping | Kestrelmoor Holdings\n" +
		"=== FILE 1 PAGE 2 ===\nL1: Part | Process Supplier\nL2: Bracket Arm | Painting by Ludovic [unclear] Holdings\n"
	tables := []media.TableProv{
		{File: 1, Page: 1, Bands: bands("Part", "Process", "Supplier"), Rows: 2, Lines: [][]media.TCell{
			{tcell(0, 1, "Part"), tcell(1, 1, "Process"), tcell(2, 1, "Supplier")},
			{tcell(0, 2, "Frame Rail"), tcell(1, 2, "Stamping"), tcell(2, 2, "Kestrelmoor Holdings")},
		}},
		{File: 1, Page: 2, Unanchored: true, Rows: 2, Reason: []string{"unanchored_continuation"}},
	}
	ts, status := BuildTables(context.Background(), []File{{Info: media.Info{MIMEType: "application/pdf"}}}, media.Prepared{Text: text, Tables: tables})
	if status != "" || len(ts) != 1 || len(ts[0].Rows) != 1 || ts[0].Rows[0].Kind != RowRaw {
		t.Fatalf("an unanchored continuation must keep the raw fallback: status %q units %+v", status, ts)
	}
}
