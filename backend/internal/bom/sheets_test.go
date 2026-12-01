package bom

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func xlsxBytes(t *testing.T, f *excelize.File) []byte {
	t.Helper()
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func readS(t *testing.T, b []byte) []Sheet {
	t.Helper()
	s, err := ReadSheets(context.Background(), bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestReadSheetsTwoVisibleSheets(t *testing.T) {
	f := excelize.NewFile()
	_ = f.SetCellValue("Sheet1", "A1", "Manufacturing summary")
	_, _ = f.NewSheet("Components")
	_ = f.SetSheetRow("Components", "A1", &[]any{"Material", "Country", "Supplier"})
	_ = f.SetSheetRow("Components", "A2", &[]any{"Water Treatment", "Vietnam", "Example Supplier 473 Ltd"})
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	sheets, err := ReadSheets(context.Background(), bytes.NewReader(b.Bytes()))
	if err != nil || len(sheets) != 2 {
		t.Fatalf("visible sheets: %v, %v", sheets, err)
	}
	if got := sheets[1].Rows[1][0]; got != "Water Treatment" {
		t.Fatalf("lost fact: %q", got)
	}
	if sheets[0].Title != "Sheet1" || sheets[1].Title != "Components" {
		t.Fatalf("titles = %q, %q", sheets[0].Title, sheets[1].Title)
	}
}

func TestReadRowsStaysFirstVisibleSheet(t *testing.T) {
	f := excelize.NewFile()
	_ = f.SetCellValue("Sheet1", "A1", "first")
	_, _ = f.NewSheet("Second")
	_ = f.SetCellValue("Second", "A1", "second")
	rows, err := ReadRows(bytes.NewReader(xlsxBytes(t, f)))
	if err != nil || len(rows) != 1 || rows[0][0] != "first" {
		t.Fatalf("rows = %v, %v", rows, err)
	}
}

func TestReadSheetsTitleRowMergedHeaderAndCoordinates(t *testing.T) {
	f := excelize.NewFile()
	_ = f.SetCellValue("Sheet1", "A1", "Water heater BOM")
	_ = f.MergeCell("Sheet1", "A1", "C1")
	_ = f.SetSheetRow("Sheet1", "A3", &[]any{"Part", "Country", "Qty"})
	_ = f.SetSheetRow("Sheet1", "A4", &[]any{"Motor", "Thailand", 0})
	_ = f.SetSheetRow("Sheet1", "A5", &[]any{"Fan", nil, 3})
	s := readS(t, xlsxBytes(t, f))[0]
	if !reflect.DeepEqual(s.RowNumbers, []int{1, 3, 4, 5}) {
		t.Fatalf("row numbers %v", s.RowNumbers)
	}
	if !reflect.DeepEqual(s.Columns, []int{1, 2, 3}) {
		t.Fatalf("columns %v", s.Columns)
	}
	if want := (CellRange{1, 1, 1, 3}); len(s.Merges) != 1 || s.Merges[0] != want {
		t.Fatalf("merges %v", s.Merges)
	}
	if !reflect.DeepEqual(s.Rows[0], []string{"Water heater BOM", "", ""}) {
		t.Fatalf("merged header duplicated: %q", s.Rows[0])
	}
	if s.Rows[2][2] != "0" || s.Rows[3][1] != "" {
		t.Fatalf("zero vs blank: %q %q", s.Rows[2], s.Rows[3])
	}
}

func TestReadSheetsHiddenSheetRowColumnExcluded(t *testing.T) {
	f := excelize.NewFile()
	_ = f.SetSheetRow("Sheet1", "A1", &[]any{"Part", "SECRET-COL", "Country", "Unknown"})
	_ = f.SetSheetRow("Sheet1", "A2", &[]any{"Motor", "x", "Thailand", "u"})
	_ = f.SetSheetRow("Sheet1", "A3", &[]any{"HIDDEN-ROW", "x", "China", "u"})
	_ = f.SetRowVisible("Sheet1", 3, false)
	_ = f.SetColVisible("Sheet1", "B", false)
	_, _ = f.NewSheet("Hidden")
	_ = f.SetCellValue("Hidden", "A1", "HIDDEN-SHEET")
	_ = f.SetSheetVisible("Hidden", false)
	sheets := readS(t, xlsxBytes(t, f))
	if len(sheets) != 1 {
		t.Fatalf("sheets %d", len(sheets))
	}
	s := sheets[0]
	if !reflect.DeepEqual(s.Columns, []int{1, 3, 4}) || !reflect.DeepEqual(s.RowNumbers, []int{1, 2}) {
		t.Fatalf("cols %v rows %v", s.Columns, s.RowNumbers)
	}
	if got := fmt.Sprint(s); strings.Contains(got, "SECRET-COL") || strings.Contains(got, "HIDDEN") {
		t.Fatalf("hidden content leaked: %s", got)
	}
	if s.Rows[1][2] != "u" {
		t.Fatalf("unknown visible column lost: %q", s.Rows[1])
	}
}

func TestReadSheetsFormulaCachedValueOnly(t *testing.T) {
	f := excelize.NewFile()
	_ = f.SetCellValue("Sheet1", "A1", 2)
	_ = f.SetCellFormula("Sheet1", "B1", "SUM(A1,40)")
	_ = f.SetCellFormula("Sheet1", "C1", `HYPERLINK("http://example.invalid/leak","go")`)
	b := xlsxBytes(t, f)
	s := readS(t, b)[0]
	got := fmt.Sprint(s.Rows)
	if strings.Contains(got, "SUM") || strings.Contains(got, "example.invalid") {
		t.Fatalf("formula text leaked: %s", got)
	}
}

func TestReadSheetsExcludesCommentsPropertiesDefinedNames(t *testing.T) {
	f := excelize.NewFile()
	_ = f.SetCellValue("Sheet1", "A1", "Motor")
	_ = f.AddComment("Sheet1", excelize.Comment{Cell: "A1", Author: "AUTHOR-CANARY", Text: "COMMENT-CANARY"})
	_ = f.SetDocProps(&excelize.DocProperties{Creator: "CREATOR-CANARY", Title: "TITLE-CANARY"})
	_ = f.SetDefinedName(&excelize.DefinedName{Name: "NAME_CANARY", RefersTo: "Sheet1!$A$1"})
	s := readS(t, xlsxBytes(t, f))
	got := fmt.Sprint(s)
	for _, c := range []string{"CANARY"} {
		if strings.Contains(got, c) {
			t.Fatalf("metadata leaked: %s", got)
		}
	}
}

func TestReadSheetsCSV(t *testing.T) {
	in := "Title line\n\nPart,Country,Extra\n\"Motor, small\",Thailand,\"multi\nline\"\nFan,,0\n"
	s, err := ReadSheets(context.Background(), strings.NewReader(in))
	if err != nil || len(s) != 1 {
		t.Fatalf("%v %v", s, err)
	}
	if !reflect.DeepEqual(s[0].RowNumbers, []int{1, 3, 4, 6}) || !reflect.DeepEqual(s[0].Columns, []int{1, 2, 3}) {
		t.Fatalf("%v %v", s[0].RowNumbers, s[0].Columns)
	}
	if s[0].Rows[2][0] != "Motor, small" || s[0].Rows[2][2] != "multi\nline" || s[0].Rows[3][1] != "" || s[0].Rows[3][2] != "0" {
		t.Fatalf("rows %q", s[0].Rows)
	}
	if s[0].Title != "" {
		t.Fatal("csv has no title")
	}
}

func TestReadSheetsCSVKeepsLeadingSpacesAndRefusesSpaceBeforeQuote(t *testing.T) {
	s, err := ReadSheets(context.Background(), strings.NewReader("Part,Note\nMotor,  indented\n"))
	if err != nil || s[0].Rows[1][1] != "  indented" {
		t.Fatalf("leading spaces were altered: %v %v", err, s)
	}
	for _, in := range []string{"a, \"b,c\"\n", "a,\"unterminated\n", "a,b\"c\n"} {
		if _, err := ReadSheets(context.Background(), strings.NewReader(in)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: malformed CSV was accepted: %v", in, err)
		}
	}
}

func TestReadSheetsRefusals(t *testing.T) {
	ctx := context.Background()
	cases := map[string]struct {
		in   []byte
		want error
	}{}
	big := bytes.Repeat([]byte("a,b\n"), (5<<20)/4+10)
	cases["oversized"] = struct {
		in   []byte
		want error
	}{big, ErrLimit}
	cases["binary"] = struct {
		in   []byte
		want error
	}{[]byte("a,b\x00\n"), ErrInvalid}
	good := xlsxBytes(t, excelize.NewFile())
	cases["truncated"] = struct {
		in   []byte
		want error
	}{good[:len(good)/2], ErrInvalid}
	var wide strings.Builder
	for i := 0; i < 70; i++ {
		wide.WriteString("x,")
	}
	cases["wide"] = struct {
		in   []byte
		want error
	}{[]byte(wide.String() + "\n"), ErrInvalid}
	cases["longcell"] = struct {
		in   []byte
		want error
	}{[]byte("a," + strings.Repeat("z", maxFieldLen+1) + "\n"), ErrInvalid}
	cases["tall"] = struct {
		in   []byte
		want error
	}{[]byte(strings.Repeat("a,b\n", maxScannedRows+1)), ErrLimit}
	for name, c := range cases {
		_, err := ReadSheets(ctx, bytes.NewReader(c.in))
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v", name, err)
			continue
		}
		if strings.Contains(err.Error(), "zzzz") {
			t.Errorf("%s: error carries content", name)
		}
	}
}

func TestReadSheetsTooManySheets(t *testing.T) {
	f := excelize.NewFile()
	for i := 2; i <= 11; i++ {
		_, _ = f.NewSheet(fmt.Sprintf("S%d", i))
	}
	if _, err := ReadSheets(context.Background(), bytes.NewReader(xlsxBytes(t, f))); !errors.Is(err, ErrLimit) {
		t.Fatalf("11 visible sheets: %v", err)
	}
	f = excelize.NewFile()
	for i := 2; i <= 65; i++ {
		n := fmt.Sprintf("S%d", i)
		_, _ = f.NewSheet(n)
		_ = f.SetSheetVisible(n, false)
	}
	if _, err := ReadSheets(context.Background(), bytes.NewReader(xlsxBytes(t, f))); !errors.Is(err, ErrLimit) {
		t.Fatalf("65 sheet entries: %v", err)
	}
}

func TestReadSheetsWorkbookRowAndColumnCaps(t *testing.T) {
	f := excelize.NewFile()
	_ = f.SetCellValue("Sheet1", "XFD2", "x")
	if _, err := ReadSheets(context.Background(), bytes.NewReader(xlsxBytes(t, f))); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wide: %v", err)
	}
	f = excelize.NewFile()
	_ = f.SetCellValue("Sheet1", "A1", "x")
	_, _ = f.NewSheet("B")
	_ = f.SetCellValue("B", "A600", "y")
	_, _ = f.NewSheet("C")
	_ = f.SetCellValue("C", "A600", "y")
	if _, err := ReadSheets(context.Background(), bytes.NewReader(xlsxBytes(t, f))); !errors.Is(err, ErrLimit) {
		t.Fatalf("rows are counted per workbook, not per sheet: %v", err)
	}
}

func TestReadSheetsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := excelize.NewFile()
	_ = f.SetCellValue("Sheet1", "A1", "x")
	if _, err := ReadSheets(ctx, bytes.NewReader(xlsxBytes(t, f))); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestReadSheetsZipBombRefused(t *testing.T) {
	good := xlsxBytes(t, excelize.NewFile())
	zr, _ := zip.NewReader(bytes.NewReader(good), int64(len(good)))
	var bomb bytes.Buffer
	zw := zip.NewWriter(&bomb)
	for _, zf := range zr.File {
		w, _ := zw.Create(zf.Name)
		rc, _ := zf.Open()
		var b bytes.Buffer
		b.ReadFrom(rc)
		rc.Close()
		w.Write(b.Bytes())
	}
	zeros := make([]byte, 1<<20)
	for i := 0; i < 40; i++ {
		w, _ := zw.Create(fmt.Sprintf("xl/media/pad%d.bin", i))
		for j := 0; j < 15; j++ {
			w.Write(zeros)
		}
	}
	zw.Close()
	if _, err := ReadSheets(context.Background(), bytes.NewReader(bomb.Bytes())); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bomb accepted: %v", err)
	}
}
