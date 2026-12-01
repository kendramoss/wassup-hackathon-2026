package bom

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

const (
	hiddenMark  = "HIDDENSHEETMARK3301"
	hiddenRow   = "HIDDENROWMARK4402"
	hiddenCol   = "HIDDENCOLMARK5503"
	commentMark = "COMMENTMARK6604"
	propMark    = "DOCPROPMARK7705"
	formulaText = "SUM(A1:A9)"
	sheetSecret = "Customer Quillmere Sheet"
)

func buildXLSX(t *testing.T, fn func(f *excelize.File)) []byte {
	t.Helper()
	f := excelize.NewFile()
	fn(f)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestXLSXPolicyExcludesHiddenSheetsRowsColumnsAndMetadata(t *testing.T) {
	data := buildXLSX(t, func(f *excelize.File) {
		// The FIRST sheet is hidden: the visible BOM is the second.
		first := f.GetSheetName(0)
		_ = f.SetSheetName(first, sheetSecret)
		bom, _ := f.NewSheet("BOM")
		f.SetActiveSheet(bom)
		for i, v := range [][]any{{"name", "country", "internal cost"}, {"motor", "China", hiddenCol}, {"fan " + hiddenRow, "Japan", "x"}, {"cord", "Vietnam", "y"}} {
			cell, _ := excelize.CoordinatesToCellName(1, i+1)
			_ = f.SetSheetRow("BOM", cell, &v)
		}
		_ = f.SetSheetRow(sheetSecret, "A1", &[]any{"name", "country"})
		_ = f.SetSheetRow(sheetSecret, "A2", &[]any{hiddenMark, "Spain"})
		_ = f.SetSheetVisible(sheetSecret, false)
		_ = f.SetRowVisible("BOM", 3, false)
		_ = f.SetColVisible("BOM", "C", false)
		_ = f.AddComment("BOM", excelize.Comment{Cell: "A2", Author: "Someone", Paragraph: []excelize.RichTextRun{{Text: commentMark}}})
		_ = f.SetDocProps(&excelize.DocProperties{Creator: propMark, Title: propMark})
		_ = f.SetCellFormula("BOM", "D2", formulaText)
	})
	rows, err := ReadRows(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	all := ""
	for _, r := range rows {
		all += strings.Join(r, "|") + "\n"
	}
	for _, leak := range []string{hiddenMark, hiddenRow, hiddenCol, commentMark, propMark, formulaText, "internal cost", sheetSecret} {
		if strings.Contains(all, leak) {
			t.Errorf("%q reached the prepared rows:\n%s", leak, all)
		}
	}
	if len(rows) != 3 || rows[1][0] != "motor" || rows[2][0] != "cord" || rows[2][1] != "Vietnam" {
		t.Fatalf("visible rows lost or misaligned: %v", rows)
	}
}

// hideSheet marks a sheet hidden directly in workbook.xml (the library will
// not hide the last visible one).
func hideSheet(t *testing.T, data []byte, name string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		if f.Name == "xl/workbook.xml" {
			b = bytes.Replace(b, []byte(`<sheet name="`+name+`"`), []byte(`<sheet name="`+name+`" state="hidden"`), 1)
		}
		w, _ := zw.Create(f.Name)
		_, _ = w.Write(b)
	}
	_ = zw.Close()
	return out.Bytes()
}

func TestXLSXWithOnlyHiddenSheetsIsRefused(t *testing.T) {
	data := buildXLSX(t, func(f *excelize.File) {
		_ = f.SetSheetRow("Sheet1", "A1", &[]any{"name", "country"})
		two, _ := f.NewSheet("Two")
		f.SetActiveSheet(two)
		_ = f.SetSheetVisible("Sheet1", false)
	})
	data = hideSheet(t, data, "Two")
	if rows, err := ReadRows(bytes.NewReader(data)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a workbook with no visible sheet was read: %v %v", rows, err)
	}
}

func TestParserErrorsNeverCarryRawParserOrSheetText(t *testing.T) {
	data := buildXLSX(t, func(f *excelize.File) {
		_ = f.SetSheetName("Sheet1", sheetSecret)
		_ = f.SetSheetRow(sheetSecret, "A1", &[]any{"name", "country"})
	})
	bad := append([]byte{}, data[:len(data)/2]...) // truncated zip
	_, err := ReadRows(bytes.NewReader(bad))
	if err == nil {
		t.Fatal("a damaged workbook was accepted")
	}
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	for _, leak := range []string{sheetSecret, "zip:", "xml", "unexpected EOF", "EOF"} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("error carries raw parser text %q: %v", leak, err)
		}
	}
	_, err = ReadRows(strings.NewReader("name,country\n\"unterminated,China\n"))
	if err == nil || strings.Contains(err.Error(), "line ") || strings.Contains(err.Error(), "column") || strings.Contains(err.Error(), "extraneous") {
		t.Fatalf("csv error carries raw parser text: %v", err)
	}
}

func TestExcessColumnsAreRefusedNotSilentlyTruncated(t *testing.T) {
	var cols []string
	for i := 0; i < maxSheetCols+3; i++ {
		cols = append(cols, "c")
	}
	header := strings.Join(cols, ",")
	_, err := ReadRows(strings.NewReader(header + "\n" + header + "\n"))
	if err == nil || !errors.Is(err, ErrInvalid) {
		t.Fatalf("cells beyond the column limit were silently dropped: %v", err)
	}
	// trailing empty columns are fine
	okRow := strings.Repeat("a,", 5) + strings.Repeat(",", maxSheetCols+5)
	if _, err := ReadRows(strings.NewReader("name,country\n" + okRow + "\n")); err != nil {
		t.Fatalf("empty trailing cells refused: %v", err)
	}
}

func TestBinaryOrNonTextContentIsNotParsedAsCSV(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0, 1, 2, 3, 255}, 40)...)
	for name, b := range map[string][]byte{"png bytes": png, "nul in text": []byte("name,country\nmotor,Chi\x00na\n"), "invalid utf8": []byte("name,country\nmotor,\xff\xfe\n")} {
		if _, err := ReadRows(bytes.NewReader(b)); err == nil || !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestCSVAndWorkbookNumbersAndCountriesAreKeptExactly(t *testing.T) {
	csv := "name,country,qty,unit cost\nmotor,China,12500,0.25\nfan,Côte d'Ivoire,007,\"1,234.50\"\ncord,,3,\n"
	rows, err := ReadRows(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"name", "country", "qty", "unit cost"}, {"motor", "China", "12500", "0.25"}, {"fan", "Côte d'Ivoire", "007", "1,234.50"}, {"cord", "", "3", ""}}
	for i := range want {
		if strings.Join(rows[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("row %d = %v, want %v", i, rows[i], want[i])
		}
	}
}
