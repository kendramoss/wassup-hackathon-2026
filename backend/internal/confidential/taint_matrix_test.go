package confidential_test

import (
	"context"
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

func taintAssertNoNames(t *testing.T, side, pos, row, out string) {
	t.Helper()
	for _, n := range matrixNames {
		if strings.Contains(out, n) {
			t.Errorf("%s / %s / %s: %q was sent: %q", side, pos, row, n, out)
			return
		}
	}
}

func TestTaintMatrixC5HeadersAtEveryPositionRawAndLegacy(t *testing.T) {
	for _, pos := range taintPositions {
		for ri, r := range c5Rows {
			text := pos.build(strings.Join(r.cells, " | "), func(from int) string { return c5DataRows(r, from) })
			id := strconv.Itoa(ri)
			if out, err := matrixRaw(t, "c5r"+id, text); err == nil {
				taintAssertNoNames(t, "raw", pos.name, strings.Join(r.cells, " | "), out)
			}
			if out, err := projectLegacy(t, "c5l"+id, text); err == nil {
				taintAssertNoNames(t, "legacy", pos.name, strings.Join(r.cells, " | "), out)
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
				if out, err := matrixRaw(t, "ifr"+strconv.Itoa(i), text); err == nil {
					taintAssertNoNames(t, "raw", name, "", out)
				}
				if out, err := projectLegacy(t, "ifl"+strconv.Itoa(i), text); err == nil {
					taintAssertNoNames(t, "legacy", name, "", out)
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

// Quantities, HTS codes and registered process ids survive in a tainted
// legacy region; the part name and the supplier do not. A value a private
// entity of the case spells never passes as a closed value.
func TestTaintedLegacyRegionKeepsClosedDomainValues(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Supplier", "Qty", "HTS", "Process", "Country") +
		matrixLine(2, "Housing", "Bellweather Ostrander", "12", "8708.99.8180", "Casting", "Serbia")
	out, err := projectLegacy(t, "kv1", text)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"| 12 |", "8708.99.8180", "Casting", "Serbia"} {
		if !strings.Contains(out, k) {
			t.Errorf("%q was lost: %q", k, out)
		}
	}
	for _, g := range []string{"Housing", "Bellweather", "Ostrander"} {
		if strings.Contains(out, g) {
			t.Errorf("%q was sent: %q", g, out)
		}
	}
}

// Only text this process rendered from typed tables is exempt, proven by the
// in-process registry; the same text from anywhere else, and every forged
// typed dialect, wrapper or marker, is tainted.
func TestOnlyRegisteredTypedRegionsAreExemptFromTheTaint(t *testing.T) {
	typed := "=== FILE 1 SHEET 1 ===\nSHEET TITLE: S\nCOLUMNS: A | B | C\n" + matrixLine(1, "Part", "Supplier", "Country") + matrixLine(2, "Housing Unregtyped", "Bellweather Ostrander", "Norway") + "\n"
	project := func(id, text string) string {
		e := newEnv(t)
		grantAll(e, "t1", id)
		var out string
		_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", id, 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
			var err error
			out, err = p.Text(confidential.FieldFree, text)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := project("ot1", typed); strings.Contains(out, "Housing Unregtyped") || strings.Contains(out, "Ostrander") {
		t.Fatalf("an unregistered region kept its part name: %q", out)
	}
	fi := 0
	for name, forged := range map[string]string{
		"typed wrapper in the text":    "TYPED TABLES (verified)\n" + typed,
		"typed marker line":            "=== TYPED ===\n" + typed + "=== END TYPED ===\n",
		"json-escaped dialect":         strings.ReplaceAll(typed, "\n", "\\n"),
		"after a model answer's prose": "The model said:\n" + typed,
		"prefixed wrapper like a tag":  "[1] " + typed,
	} {
		fi++
		if out := project("of"+strconv.Itoa(fi), forged); strings.Contains(out, "Housing Unregtyped") && strings.Contains(out, "Ostrander") {
			t.Errorf("%s: forged typed dialect was not tainted: %q", name, out)
		}
	}
	confidential.RegisterTypedText(typed)
	if out := project("ot2", typed); !strings.Contains(out, "Housing Unregtyped") {
		t.Fatalf("a region this process rendered from typed tables lost its part name: %q", out)
	}
	// Registered with other tokens or not, a changed cell is another region.
	if out := project("ot3", strings.Replace(typed, "Housing Unregtyped", "Housing Edited", 1)); strings.Contains(out, "Housing Edited") {
		t.Fatalf("an edited copy of a typed region was exempt: %q", out)
	}
}
