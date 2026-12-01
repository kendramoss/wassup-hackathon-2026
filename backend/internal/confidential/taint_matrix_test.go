package confidential_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// AMENDMENT 2: every C5 header row (a party header with a unit, quantity,
// year, currency or percent sibling) and every I-F row (a one-cell party line
// before a table) at every position, on the raw fallback and the legacy text.
// Nothing here reads a header: the party word taints the region.

type c5Row struct {
	cells []string
	stem  int
}

var c5Rows = []c5Row{
	{[]string{"Part", "Supplier 1", "kg"}, 1},
	{[]string{"Part", "Supplier 1", "Unit", "Qty"}, 1},
	{[]string{"Part", "Supplier Code 2", "Qty", "2026"}, 1},
	{[]string{"Part", "Preferred Vendor", "Country", "Japan"}, 1},
	{[]string{"Part", "Approved Supplier", "2026"}, 1},
	{[]string{"Part", "Approved Supplier", "1"}, 1},
	{[]string{"Part", "Approved Supplier", "Qty", "Unit", "Price", "2026"}, 1},
	{[]string{"Supplier 1", "2025", "2026"}, 0},
	{[]string{"Part", "Approved Supplier", "Qty 2026"}, 1},
	{[]string{"Part", "Vendor Region", "Lead time days"}, 1},
	{[]string{"Part", "Supplier Location", "Total USD"}, 1},
	{[]string{"Approved Supplier", "USD"}, 0},
	{[]string{"Supplier 1", "%"}, 0},
	{[]string{"Supplier Region", "Q1", "Q2"}, 0},
	{[]string{"Part", "Approved Supplier", "EUR"}, 1},
	{[]string{"Part", "Supplier 1", "Unit"}, 1},
	{[]string{"Supplier 1", "Unit", "Qty"}, 0},
	{[]string{"Part", "Supplier", "Unit", "Qty"}, 1},
}

func c5DataRows(r c5Row, from int) string {
	var b strings.Builder
	for i, name := range []string{"Bellweather Ostrander", "Tarquin Oddleigh"} {
		cells := make([]string, len(r.cells))
		for c := range cells {
			if c == r.stem {
				cells[c] = name
			} else {
				cells[c] = []string{"Housing", "Gasket"}[i]
			}
		}
		b.WriteString(matrixLine(from+i, cells...))
	}
	return b.String()
}

type taintPosition struct {
	name  string
	build func(header string, data func(from int) string) string
}

var taintPositions = []taintPosition{
	{"first line", func(h string, d func(int) string) string { return "=== FILE 1 PAGE 1 ===\n" + "L1: " + h + "\n" + d(2) }},
	{"after quotation no", func(h string, d func(int) string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Quotation", "No. 4471") + "L2: " + h + "\n" + d(3)
	}},
	{"after date page line", func(h string, d func(int) string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Date", "2026-11-01", "Page 1") + "L2: " + h + "\n" + d(3)
	}},
	{"second table after blank line", func(h string, d func(int) string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Qty") + matrixLine(2, "Seal", "3") + "\nL3: " + h + "\n" + d(4)
	}},
	{"directly after a table", func(h string, d func(int) string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Qty") + matrixLine(2, "Seal", "3") + "L3: " + h + "\n" + d(4)
	}},
	{"after a one-cell title", func(h string, d func(int) string) string {
		return "=== FILE 1 PAGE 1 ===\nL1: Bill of materials\nL2: " + h + "\n" + d(3)
	}},
	{"continuation page", func(h string, d func(int) string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Supplier", "Qty") + matrixLine(2, "Seal", "Wren Quillfeather", "3") +
			"=== FILE 1 PAGE 2 ===\nL1: " + h + "\n" + d(2)
	}},
}

func TestTaintMatrixC5HeadersAtEveryPositionRawAndLegacy(t *testing.T) {
	for _, pos := range taintPositions {
		for ri, r := range c5Rows {
			text := pos.build(strings.Join(r.cells, " | "), func(from int) string { return c5DataRows(r, from) })
			id := strconv.Itoa(ri)
			row := strings.Join(r.cells, " | ")
			if out, err := matrixRaw(t, "c5r"+id, text); !errors.Is(err, confidential.ErrTabularParty) {
				t.Errorf("raw / %s / %s: not refused as party table text (%v): %q", pos.name, row, err, out)
			}
			if out, err := projectLegacy(t, "c5l"+id, text); !errors.Is(err, confidential.ErrTabularParty) {
				t.Errorf("legacy / %s / %s: not refused as party table text (%v): %q", pos.name, row, err, out)
			}
		}
	}
}

var ifLines = []string{"Supplier", "Supplier 1", "Vendor Details", "Approved Supplier", "Supplier Name:", "Suppliers"}

func TestTaintMatrixOneCellPartyLineBeforeATableRawAndLegacy(t *testing.T) {
	shapes := map[string]string{
		"name first":  matrixLine(2, "Bellweather Ostrander", "Housing", "4") + matrixLine(3, "Tarquin Oddleigh", "Gasket", "5"),
		"name second": matrixLine(2, "Housing", "Bellweather Ostrander", "4") + matrixLine(3, "Gasket", "Tarquin Oddleigh", "5"),
		"two cells":   matrixLine(2, "Bellweather Ostrander", "4") + matrixLine(3, "Tarquin Oddleigh", "5"),
	}
	i := 0
	for _, line := range ifLines {
		for shape, rows := range shapes {
			for _, pos := range []string{"first", "after one-cell title", "after blank line"} {
				i++
				pre := "=== FILE 1 PAGE 1 ===\n"
				switch pos {
				case "after one-cell title":
					pre += "L0: Bill of materials\n"
				case "after blank line":
					pre += matrixLine(0, "Part", "Qty") + "\n"
				}
				text := pre + "L1: " + line + "\n" + rows
				name := line + " / " + shape + " / " + pos
				if out, err := matrixRaw(t, "ifr"+strconv.Itoa(i), text); !errors.Is(err, confidential.ErrTabularParty) {
					t.Errorf("raw / %s: not refused as party table text (%v): %q", name, err, out)
				}
				if out, err := projectLegacy(t, "ifl"+strconv.Itoa(i), text); !errors.Is(err, confidential.ErrTabularParty) {
					t.Errorf("legacy / %s: not refused as party table text (%v): %q", name, err, out)
				}
			}
		}
	}
}

// Untainted regions behave as before: no party word, nothing changes.
func TestTaintDoesNotTouchARegionWithoutAPartyWord(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Process", "Country") + matrixLine(2, "Housing", "Casting", "Norway") + matrixLine(3, "Gasket", "Machining", "Greece")
	if out, err := matrixRaw(t, "un1", text); err != nil || !strings.Contains(out, "Housing") || !strings.Contains(out, "Greece") {
		t.Fatalf("raw: %v %q", err, out)
	}
	out, err := projectLegacy(t, "un2", text)
	if err != nil || !strings.Contains(out, "Housing") || !strings.Contains(out, "Gasket") || !strings.Contains(out, "Greece") {
		t.Fatalf("legacy: %v %q", err, out)
	}
}
