package extract

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

func tcell(band, line int, text string) media.TCell {
	return media.TCell{Band: band, Line: line, Text: text}
}

func bands(headers ...string) []media.Band {
	out := make([]media.Band, len(headers))
	for i, h := range headers {
		out[i] = media.Band{Anchor: true, HeaderWords: strings.Fields(h)}
	}
	return out
}

const ocrTwoPages = "=== FILE 1 PAGE 1 ===\nL1: Axle costs\nL2: Part | Process | Supplier Contact Country\nL3: Rear Axle | Casting | Bellweather Ostrander Oakhurst Lindgren Norway\n" +
	"=== FILE 1 PAGE 2 ===\nL1: Wheel Hub | Coating | Bellweather Ostrander Oakhurst Lindgren Egypt\n"

func fullTables() []media.TableProv {
	return []media.TableProv{
		{File: 1, Page: 1, Bands: bands("Part", "Process", "Supplier", "Contact", "Country"), Rows: 3, Lines: [][]media.TCell{
			{tcell(0, 2, "Part"), tcell(1, 2, "Process"), tcell(2, 2, "Supplier"), tcell(3, 2, "Contact"), tcell(4, 2, "Country")},
			{tcell(0, 3, "Rear Axle"), tcell(1, 3, "Casting"), tcell(2, 3, "Bellweather Ostrander"), tcell(3, 3, "Oakhurst Lindgren"), tcell(4, 3, "Norway")},
		}},
		{File: 1, Page: 2, Continued: true, Bands: bands("", "", "", "", ""), Rows: 1, Lines: [][]media.TCell{
			{tcell(0, 1, "Wheel Hub"), tcell(1, 1, "Coating"), tcell(2, 1, "Bellweather Ostrander"), tcell(3, 1, "Oakhurst Lindgren"), tcell(4, 1, "Egypt")},
		}},
	}
}

func TestBuildTablesSplitsFusedLegacyBandsAndCarriesHeaders(t *testing.T) {
	prepared := media.Prepared{Text: ocrTwoPages, Tables: fullTables()}
	files := []File{{Info: media.Info{MIMEType: "application/pdf", Pages: 2}, Data: []byte("%PDF-")}}
	ts, status := BuildTables(context.Background(), files, prepared)
	if status != "" || len(ts) != 2 {
		t.Fatalf("status %q, %d units", status, len(ts))
	}
	if err := ValidateTables(ts); err != nil {
		t.Fatal(err)
	}
	if ts[0].Rows[0].Kind != RowText || ts[0].Rows[0].Row != 1 {
		t.Fatalf("the title line must stay a plain line at its own number: %+v", ts[0].Rows[0])
	}
	if ts[1].Rows[0].Kind != RowCarry || strings.Join(ts[1].Rows[0].Cells, "|") != "Part|Process|Supplier|Contact|Country" {
		t.Fatalf("page 2 must carry page 1 header cells: %+v", ts[1].Rows[0])
	}
	got := RenderTables(ts)
	for _, want := range []string{"=== FILE 1 PAGE 1 ===", "L2: Part | Process | Supplier | Contact | Country", "L3: Rear Axle | Casting | Bellweather Ostrander | Oakhurst Lindgren | Norway", "L1: Wheel Hub | Coating | Bellweather Ostrander | Oakhurst Lindgren | Egypt"} {
		if !strings.Contains(got, want) {
			t.Errorf("canonical render lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Carry") || strings.Contains(strings.ToLower(got), "carry") {
		t.Errorf("a carry row must never be rendered: %s", got)
	}
	if got == ocrTwoPages {
		t.Error("the canonical render must differ from the fused legacy text where bands were split")
	}
}

func TestBuildTablesPartialTableKeepsEveryLegacyLineAsRaw(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\nL1: Part | Process | Supplier Contact Country\nL2: A | Casting | X Y Z Norway\nL3: wrapped note\nL4: D | Machining | X Y Z Greece\nL5: E | Assembly | X Y Z Egypt\n"
	tp := fullTables()[0]
	tp.Rows = 5
	tp.Partial = true
	tp.Reason = []string{"skipped_rows"}
	tp.Lines = tp.Lines[:1]
	ts, _ := BuildTables(context.Background(), []File{{Info: media.Info{MIMEType: "application/pdf", Pages: 1}, Data: []byte("%PDF-")}}, media.Prepared{Text: text, Tables: []media.TableProv{tp}})
	if len(ts) != 1 || len(ts[0].Rows) != 1 || ts[0].Rows[0].Kind != RowRaw {
		t.Fatalf("a partial table must keep the whole file as legacy text: %+v", ts)
	}
	if !strings.Contains(strings.Join(ts[0].Reason, ","), "legacy_fallback") || !strings.Contains(strings.Join(ts[0].Reason, ","), "skipped_rows") {
		t.Fatalf("the fallback must be reported: %v", ts[0].Reason)
	}
	got := RenderTables(ts)
	for _, line := range []string{"L3: wrapped note", "L4: D | Machining | X Y Z Greece", "L5: E | Assembly | X Y Z Egypt"} {
		if !strings.Contains(got, line) {
			t.Errorf("row after the wrapped line was dropped: %q", line)
		}
	}
}

func TestBuildTablesUncoveredTableRowAndUnanchoredPagesFallBack(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\nL1: Part | Process | Supplier Contact Country\nL2: A | Casting | X Y Z Norway\nL3: B | Machining | X Y Z Greece\n"
	files := []File{{Info: media.Info{MIMEType: "application/pdf", Pages: 1}, Data: []byte("%PDF-")}}
	tp := fullTables()[0]
	tp.Rows = 3
	tp.Lines = [][]media.TCell{
		{tcell(0, 1, "Part"), tcell(1, 1, "Process"), tcell(2, 1, "Supplier")},
		{tcell(0, 2, "A"), tcell(1, 2, "Casting")},
	}
	if ts, _ := BuildTables(context.Background(), files, media.Prepared{Text: text, Tables: []media.TableProv{tp}}); len(ts) != 1 || ts[0].Rows[0].Kind != RowRaw {
		t.Fatalf("an uncovered line that is a table row must force the legacy text: %+v", ts)
	}
	un := media.TableProv{File: 1, Page: 1, Unanchored: true, Rows: 3, Reason: []string{"fused_band"}}
	ts, _ := BuildTables(context.Background(), files, media.Prepared{Text: text, Tables: []media.TableProv{un}})
	if len(ts) != 1 || ts[0].Rows[0].Kind != RowRaw || !strings.Contains(strings.Join(ts[0].Reason, ","), "fused_band") {
		t.Fatalf("an unanchored table is reported and kept as legacy text: %+v", ts)
	}
}

func TestBuildTablesPlainLinesOutsideTableStayPlainLinesNotCovered(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\nL1: Page title only\nL2: more prose here\n"
	files := []File{{Info: media.Info{MIMEType: "application/pdf", Pages: 1}, Data: []byte("%PDF-")}}
	ts, _ := BuildTables(context.Background(), files, media.Prepared{Text: text})
	if len(ts) != 1 || len(ts[0].Rows) != 2 || ts[0].Rows[1].Kind != RowText {
		t.Fatalf("prose page: %+v", ts)
	}
	if RenderTables(ts) != text {
		t.Fatalf("a prose page must render exactly as before: %q", RenderTables(ts))
	}
}

func TestValidateTablesRefusesMalformedAndOversize(t *testing.T) {
	ok := TableFact{File: 1, Part: 1, Source: TableSheet, Rows: []RowFact{{Row: 1, Cells: []string{"a"}}}}
	cases := map[string]TableFact{
		"source":  {File: 1, Part: 1, Source: "x"},
		"kind":    {File: 1, Part: 1, Source: TableSheet, Rows: []RowFact{{Kind: "role:country"}}},
		"reason":  {File: 1, Part: 1, Source: TableSheet, Reason: []string{"Bellweather Ostrander"}},
		"rawmix":  {File: 1, Part: 1, Source: TableOCR, Rows: []RowFact{{Kind: RowRaw, Text: "x"}, {Row: 2}}},
		"text":    {File: 1, Part: 1, Source: TableSheet, Rows: []RowFact{{Row: 1, Cells: []string{"a"}, Text: "hidden"}}},
		"long":    {File: 1, Part: 1, Source: TableSheet, Rows: []RowFact{{Row: 1, Cells: []string{strings.Repeat("x", MaxTableCellRune+1)}}}},
		"cols":    {File: 1, Part: 1, Source: TableSheet, Rows: []RowFact{{Row: 1, Cells: make([]string, MaxTableCols+1)}}},
		"file":    {File: 0, Part: 1, Source: TableSheet},
		"badrow":  {File: 1, Part: 1, Source: TableSheet, Rows: []RowFact{{Row: -1}}},
		"overrow": {File: 1, Part: 1, Source: TableSheet, Rows: make([]RowFact, MaxTableRows+1)},
	}
	if err := ValidateTables([]TableFact{ok}); err != nil {
		t.Fatal(err)
	}
	for name, c := range cases {
		err := ValidateTables([]TableFact{c})
		if !errors.Is(err, ErrTables) {
			t.Errorf("%s accepted", name)
		} else if strings.Contains(err.Error(), "Bellweather") {
			t.Errorf("%s: the error carries a value", name)
		}
	}
	if err := ValidateTables([]TableFact{ok, ok}); err == nil {
		t.Error("out of order or repeated units accepted")
	}
}

func TestSheetTablesRenderExactlyTheLegacySheetText(t *testing.T) {
	f := excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "BOM")
	rows := [][]any{
		{"Costs for Acme"},
		{"Part", "Supplier", "Country", "Qty"},
		{"Housing", "Bellweather Ostrander", "Vietnam", 4},
		{"Pipe | tee", "Oakhurst \"Lindgren\"", "China", nil},
	}
	for i, r := range rows {
		r := r
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("BOM", cell, &r)
	}
	_ = f.MergeCell("BOM", "A1", "D1")
	file := xlsxFile(t, f)
	ts, status := BuildTables(context.Background(), []File{file}, media.Prepared{})
	if status != "" || len(ts) != 1 {
		t.Fatalf("status %q units %d", status, len(ts))
	}
	prepared, err := (&Extractor{}).PrepareMedia(context.Background(), []File{file})
	if err != nil {
		t.Fatal(err)
	}
	if got := RenderTables(ts); got != prepared.Text {
		t.Fatalf("sheet render differs from the legacy dialect:\n--- typed\n%q\n--- legacy\n%q", got, prepared.Text)
	}
}

func TestBuildTablesRefusesOversizeSheetsWithoutValues(t *testing.T) {
	f := excelize.NewFile()
	for i := 1; i <= MaxTableRows+5; i++ {
		cell, _ := excelize.CoordinatesToCellName(1, i)
		_ = f.SetCellValue("Sheet1", cell, "x")
	}
	ts, status := BuildTables(context.Background(), []File{xlsxFile(t, f)}, media.Prepared{})
	if ts != nil || status == "" {
		t.Fatalf("an oversize sheet must not build tables: %d %q", len(ts), status)
	}
}
