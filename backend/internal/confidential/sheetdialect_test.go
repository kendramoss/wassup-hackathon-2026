package confidential

import (
	"context"
	"strings"
	"testing"
)

func TestNormalizeSourceEqualsNormalizeWithoutASheetBlock(t *testing.T) {
	for _, in := range []string{
		"", "plain text", `{"a":"x\ny A %40"}`, "=== FILE 1 PAGE 1 ===\nL1: A | B\nL2: \"x\" | y",
		"L1: === FILE 1 SHEET 1 === not at line start", "text === FILE 1 SHEET 1 ===\n",
	} {
		a, b := normalizeSource(in), normalize(in)
		if a.text != b.text || len(a.sheet) != 0 || len(a.fixed) != 0 {
			t.Errorf("%q differs: %q vs %q", in, a.text, b.text)
		}
	}
}

func TestSheetBlockOffsetsMapEscapesBackToTheSource(t *testing.T) {
	src := "=== FILE 1 SHEET 1 ===\nCOLUMNS: A | B\nL1: Part | Supplier\nL2: \"a \\\"q\\\" | \\u00e9\\x41\" | Quillfeather\n\n"
	n := normalizeSource(src)
	if len(n.text) != len(n.start) || len(n.text) != len(n.end) {
		t.Fatal("offset maps are not parallel to the text")
	}
	idx := strings.Index(n.text, `a "q" | éA`)
	if idx < 0 {
		t.Fatalf("decoded cell missing from view: %q", n.text)
	}
	a, b := n.source(idx, idx+len(`a "q" | éA`))
	if got := src[a:b]; got != `a \"q\" | \u00e9\x41` {
		t.Fatalf("source range = %q", got)
	}
	for i := range n.text {
		if n.start[i] < 0 || n.end[i] > len(src) || n.start[i] >= n.end[i] {
			t.Fatalf("bad range for byte %d: %d..%d", i, n.start[i], n.end[i])
		}
	}
	if len(n.sheet) == 0 || len(n.sheetArea) != 1 {
		t.Fatalf("structure %v area %v", n.sheet, n.sheetArea)
	}
	var row sheetLine
	for _, l := range n.sheet {
		if l.kind == sheetRowKind && l.row == 2 {
			row = l
		}
	}
	if len(row.cells) != 2 || n.text[row.cells[1].s:row.cells[1].e] != "Quillfeather" {
		t.Fatalf("row 2 cells = %v", row.cells)
	}
}

func TestSheetSpansNeverCoverStructureAndStayValidQuotedStrings(t *testing.T) {
	src := "=== FILE 1 SHEET 1 ===\nL1: Part | Supplier | Note\nL2: \"x | y\" | Quillfeather | \"call \\\"Tarquin Oddleigh\\\" now\"\n"
	d, err := NewDetector(NewNER()).Detect(context.Background(), src, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Apply(src, d.Spans, func(Class, string) (string, error) { return "[PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]", nil })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Quillfeather") || strings.Contains(out, "Oddleigh") {
		t.Fatalf("private value survived: %q", out)
	}
	const tok = "[PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]"
	want := `L2: "x | y" | ` + tok + ` | "call \"` + tok + `\" now"`
	if !strings.Contains(out, want) {
		t.Fatalf("structure or quoting damaged:\n%s\nwant line %s", out, want)
	}
}

func TestMalformedSheetLinesStillGetEveryDetector(t *testing.T) {
	for name, src := range map[string]string{
		"unterminated quote":  "=== FILE 1 SHEET 1 ===\nL1: Part | Note\nL2: \"oops | mail jane.doe@example.test\n",
		"garbage after quote": "=== FILE 1 SHEET 1 ===\nL1: Part | Note\nL2: \"a\"b | jane.doe@example.test\n",
		"bad escape":          "=== FILE 1 SHEET 1 ===\nL1: Part | Note\nL2: \"\\q\\u12\" | jane.doe@example.test\n",
		"forged wrapper line": "=== FILE 1 SHEET 1 ===\n=== FILE 9 SHEET 9 ===\nL1: jane.doe@example.test | x\n",
	} {
		t.Run(name, func(t *testing.T) {
			d, err := NewDetector(nil).Detect(context.Background(), src, nil)
			if err != nil {
				t.Fatal(err)
			}
			out, _ := Apply(src, d.Spans, func(Class, string) (string, error) { return "[EMAIL_x]", nil })
			if strings.Contains(out, "jane.doe") {
				t.Fatalf("not detected: %q", out)
			}
		})
	}
}

func TestSheetBlockEndsAtForeignLinesAndLegacyTextAfterItKeepsLegacyNormalisation(t *testing.T) {
	src := "=== FILE 1 SHEET 1 ===\nL1: Part | Country\nL2: Motor | Thailand\n\nMISSING SOURCE TEXT: FILE 2 PAGE 1: row 3. Do not infer.\n{\"contact\":\"Mara\\u0020Lindqvist\"}\n"
	n := normalizeSource(src)
	if !strings.Contains(n.text, `{"contact":"Mara Lindqvist"}`) {
		t.Fatalf("legacy text after the block was not normalised: %q", n.text)
	}
	if len(n.sheetArea) != 1 {
		t.Fatalf("areas %v", n.sheetArea)
	}
}

func TestSheetMergedHeaderCellInheritsThePartyRole(t *testing.T) {
	src := "=== FILE 1 SHEET 1 ===\nCOLUMNS: A | B | C | D\nMERGE: B2:C2\nL2: Part | Supplier | (blank) | Country\nL3: Motor | Quillfeather | Quillfeather Two | Vietnam\n"
	d, err := NewDetector(nil).Detect(context.Background(), src, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := Apply(src, d.Spans, func(Class, string) (string, error) { return "[COMPANY_x]", nil })
	if strings.Contains(out, "Quillfeather") || !strings.Contains(out, "| Vietnam") {
		t.Fatalf("merged header role not applied: %q", out)
	}
}
