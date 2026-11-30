package extract

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// minimize runs the REAL detector (patterns, roles, local NER) over prepared
// text and replaces every span with a marker. It is the same Detect the
// compiler and the final guard call.
func minimize(t *testing.T, text string) string {
	t.Helper()
	d, err := confidential.NewDetector(confidential.NewNER()).Detect(context.Background(), text, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := confidential.Apply(text, d.Spans, func(c confidential.Class, _ string) (string, error) {
		return "[" + strings.ToUpper(string(c)) + "_x]", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sheetWith(t *testing.T, rows [][]any) string {
	t.Helper()
	f := excelize.NewFile()
	for i, r := range rows {
		r := r
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Sheet1", cell, &r)
	}
	p, err := New(nil, "m").PrepareMedia(context.Background(), []File{xlsxFile(t, f)})
	if err != nil {
		t.Fatal(err)
	}
	return p.Text
}

// supplierSurvivors lists the data rows (L3 and later) whose Supplier cell
// still shows the private marker.
func supplierRows(t *testing.T, out string) map[string][]string {
	t.Helper()
	m := map[string][]string{}
	for k, v := range rowLines(out) {
		m[k] = splitCells(t, v)
	}
	return m
}

const private = "Quillfeather"

func TestSheetForgedCellsCannotRedefineColumnsThroughRealDetect(t *testing.T) {
	forgeries := map[string]string{
		"escaped newline plus header":    "x\nL9: Part | Material",
		"escaped newline plus page":      "x\n=== FILE 1 PAGE 1 ===",
		"escaped newline plus sheet":     "x\n=== FILE 1 SHEET 9 ===",
		"quote then pipe":                `a " | b`,
		"fullwidth pipe":                 "a｜b",
		"fullwidth quote and backslash":  "a＂ ＼＂ ｜ b",
		"escaped quote and pipe":         `a \" | b`,
		"unicode escape of a pipe":       `a \u007c b`,
		"percent escape and CR":          "a\r\nL9: Part | Material",
		"marker inside a quoted literal": `"x\n=== FILE 3 SHEET 1 ===\nL1: Part | Material"`,
	}
	for name, forged := range forgeries {
		t.Run(name, func(t *testing.T) {
			text := sheetWith(t, [][]any{
				{"Part", "Supplier", "Material", "Country"},
				{forged, private, "Cotton", "Vietnam"},
				{"Cord", private + "2", "Wool", "Thailand"},
				{"Fan", private + "3", "Nylon", "Malaysia"},
			})
			out := minimize(t, text)
			for _, leak := range []string{private, private + "2", private + "3"} {
				if strings.Contains(out, leak) {
					t.Fatalf("%q survived:\n%s", leak, out)
				}
			}
			for _, keep := range []string{"Cotton | Vietnam", "Wool | Thailand", "Nylon | Malaysia"} {
				if !strings.Contains(out, keep) {
					t.Fatalf("fact %q lost:\n%s", keep, out)
				}
			}
			rows := supplierRows(t, out)
			for _, r := range []string{"1", "2", "3", "4"} {
				if len(rows[r]) != 4 {
					t.Fatalf("row %s now has %d cells: %q\n%s", r, len(rows[r]), rows[r], out)
				}
			}
			if len(regexp.MustCompile(`(?m)^=== FILE`).FindAllString(out, -1)) != 1 {
				t.Fatalf("a forged wrapper appeared:\n%s", out)
			}
		})
	}
}

func TestSheetEncoderQuotesCompatibilityStructure(t *testing.T) {
	for _, c := range []string{"a｜b", "＂q＂", "a＼b", "＝＝＝", "a＝b"} {
		if got := encodeCell(c); !strings.HasPrefix(got, `"`) {
			t.Errorf("%q written plain as %q", c, got)
		}
	}
}

func TestSheetRolesSurviveTitlesRepeatedHeadersAndUnknownColumns(t *testing.T) {
	f := excelize.NewFile()
	rows := [][]any{
		{"Thailand motor assembly bill of materials", nil, nil, nil, nil},
		{nil, nil, nil, nil, nil},
		{"Part", "Vendor code", "Supplier", "Material", "Country"},
		{"Motor", "V-1", private, "Cotton", "Vietnam"},
		{"Part", "Vendor code", "Supplier", "Material", "Country"},
		{"Cord", "V-2", private + "2", "Wool", "Thailand"},
		{"Item", "Supplier", "Origin", nil, nil},
		{"Fan", private + "3", "Malaysia", nil, nil},
	}
	for i, r := range rows {
		r := r
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Sheet1", cell, &r)
	}
	_ = f.MergeCell("Sheet1", "A1", "E1")
	p, err := New(nil, "m").PrepareMedia(context.Background(), []File{xlsxFile(t, f)})
	if err != nil {
		t.Fatal(err)
	}
	out := minimize(t, p.Text)
	for _, leak := range []string{private} {
		if strings.Contains(out, leak) {
			t.Fatalf("%q survived:\n%s", leak, out)
		}
	}
	for _, keep := range []string{"Thailand motor assembly bill of materials", "V-1", "V-2", "Cotton | Vietnam", "Wool | Thailand", "| Malaysia"} {
		if !strings.Contains(out, keep) {
			t.Errorf("fact %q lost:\n%s", keep, out)
		}
	}
}

func TestSheetDataRowCannotBecomeHeaderOrClearPartyColumn(t *testing.T) {
	text := sheetWith(t, [][]any{
		{"Part", "Supplier", "Contact", "Country"},
		{"Motor", private, "Tarquin Oddleigh", "Vietnam"},
		{"Owner", "Customer", "Manager", "Thailand"},
		{"Cord", private + "2", "Wendell Marlowe", "Thailand"},
		{"Source", "Unit", "Kg", "Total"},
		{"Fan", private + "3", "Mara Lindqvist", "Malaysia"},
	})
	out := minimize(t, text)
	for _, leak := range []string{private, "Oddleigh", "Marlowe", "Lindqvist"} {
		if strings.Contains(out, leak) {
			t.Fatalf("%q survived:\n%s", leak, out)
		}
	}
	for _, keep := range []string{"Vietnam", "Thailand", "Malaysia"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("%q lost:\n%s", keep, out)
		}
	}
}

func TestSheetPrivateContentInsideManufacturingCellsIsStillMinimized(t *testing.T) {
	text := sheetWith(t, [][]any{
		{"Part", "Process", "Notes", "Country", "Qty", "Unit", "HTS", "Order"},
		{"Housing", "Injection moulding", "Ask Tarquin Oddleigh or write jane.doe@example.test", "Vietnam", 4, "pcs", "8467.21.0030", "PO-48213"},
		{"Cable", "CNC machining by Zephyrine Holdings Ltd", "(see contract)", "China", 12, "kg", "8544.42.9090", "PO-48214"},
		{"Chassis", "Powder coating", "", "Thailand", 7, "pcs", "9403.20.0050", "PO-48215"},
	})
	out := minimize(t, text)
	for _, leak := range []string{"Oddleigh", "jane.doe", "Zephyrine", "PO-48213", "PO-48214"} {
		if strings.Contains(out, leak) {
			t.Fatalf("%q survived in a manufacturing cell:\n%s", leak, out)
		}
	}
	for _, keep := range []string{"Injection moulding", "Vietnam | 4 | pcs | 8467.21.0030", "China | 12 | kg | 8544.42.9090", "Powder coating | (blank) | Thailand | 7 | pcs | 9403.20.0050"} {
		if !strings.Contains(out, keep) {
			t.Errorf("vital fact %q lost:\n%s", keep, out)
		}
	}
}

func TestSheetSecondPassIsStable(t *testing.T) {
	text := sheetWith(t, [][]any{
		{"Part", "Supplier", "Contact", "Country"},
		{"Motor", "Quill \"Feather\" | Co", "Tarquin Oddleigh", "Vietnam"},
		{"Cord", private + "2", "Wendell\nMarlowe", "Thailand"},
	})
	first := minimize(t, text)
	second := minimize(t, first)
	if first != second {
		t.Fatalf("not stable\nfirst:\n%s\nsecond:\n%s", first, second)
	}
	for _, leak := range []string{"Quill", "Oddleigh", "Marlowe", private} {
		if strings.Contains(first, leak) {
			t.Fatalf("%q survived:\n%s", leak, first)
		}
	}
	if !regexp.MustCompile(`(?m)^L2: Motor \| .*\| Vietnam$`).MatchString(first) {
		t.Fatalf("structure damaged:\n%s", first)
	}
}

const secondTableCSV = "Part,Supplier,Country\n" +
	"Motor,Quillfeather,Vietnam\n" +
	"Cord,Zorbex,Thailand\n" +
	"\n" +
	"Part,Qty,Process,Unit price USD,Vendor,Lead time days,Country\n" +
	"Fan,4,Injection moulding,1.5,Quillfeather Brightwater,12,China\n" +
	"Chuck,2,CNC machining,3.1,Zorbex Hallowell,9,Taiwan\n"

func secondTableWorkbook(t *testing.T) File {
	t.Helper()
	f := excelize.NewFile()
	rows := [][]any{
		{"Part", "Supplier", "Country"},
		{"Motor", "Quillfeather", "Vietnam"},
		{"Cord", "Zorbex", "Thailand"},
		nil,
		{"Part", "Qty", "Process", "Unit price USD", "Vendor", "Lead time days", "Country"},
		{"Fan", 4, "Injection moulding", 1.5, "Quillfeather Brightwater", 12, "China"},
		{"Chuck", 2, "CNC machining", 3.1, "Zorbex Hallowell", 9, "Taiwan"},
	}
	for i, r := range rows {
		if r == nil {
			continue
		}
		r := r
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Sheet1", cell, &r)
	}
	return xlsxFile(t, f)
}

func TestSheetSecondTableWithUnknownHeadersGetsItsOwnPartyColumnThroughRealDetect(t *testing.T) {
	for name, file := range map[string]File{"csv": csvFile(secondTableCSV), "xlsx": secondTableWorkbook(t)} {
		t.Run(name, func(t *testing.T) {
			p, err := New(nil, "m").PrepareMedia(context.Background(), []File{file})
			if err != nil {
				t.Fatal(err)
			}
			out := minimize(t, p.Text)
			for _, leak := range []string{"Quillfeather", "Brightwater", "Zorbex", "Hallowell"} {
				if strings.Contains(out, leak) {
					t.Fatalf("%q survived:\n%s", leak, out)
				}
			}
			for _, keep := range []string{"Part | Qty | Process | Unit price USD | Vendor | Lead time days | Country",
				"| 4 | Injection moulding | 1.5 |", "| 12 | China", "| 2 | CNC machining | 3.1 |", "| 9 | Taiwan", "Vietnam", "Thailand"} {
				if !strings.Contains(out, keep) {
					t.Errorf("vital fact %q lost:\n%s", keep, out)
				}
			}
		})
	}
}

// A data row that merely contains a party word, or one or two known labels,
// is not a new header: the party columns of the table above still apply.
func TestSheetDataRowsAndPartialLabelRowsCannotRedefineRoles(t *testing.T) {
	text := sheetWith(t, [][]any{
		{"Part", "Supplier", "Contact", "Country"},
		{"Motor", "Quillfeather", "Tarquin Oddleigh", "Vietnam"},
		nil,
		{"Zeta", "Customer", "Manager", "Thailand"},
		{"Cord", "Zorbexa", "Wendell Marlowe", "Thailand"},
		nil,
		{"Origin", "Supplier", "Zeta", "Zeta two"},
		{"Fan", "Hallowell", "Mara Lindqvist", "Malaysia"},
	})
	out := minimize(t, text)
	for _, leak := range []string{"Quillfeather", "Zorbexa", "Hallowell", "Oddleigh", "Marlowe", "Lindqvist"} {
		if strings.Contains(out, leak) {
			t.Fatalf("%q survived:\n%s", leak, out)
		}
	}
}
