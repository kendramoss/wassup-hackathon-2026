package confidential_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// The single party-header rule is judged by one matrix: every header variant
// at every table position on the raw fallback side (DocRows) and the legacy
// text side (Projector.Text). Position never matters.

var matrixNames = []string{"Bellweather", "Ostrander", "Tarquin", "Oddleigh"}

type matrixPosition struct {
	name  string
	build func(header string) string
}

func matrixLine(n int, cells ...string) string {
	return "L" + strconv.Itoa(n) + ": " + strings.Join(cells, " | ") + "\n"
}

var matrixPositions = []matrixPosition{
	{"first line", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", h, "Qty") + matrixLine(2, "Housing", "Bellweather Ostrander", "4") + matrixLine(3, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"after quotation no", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Quotation", "No. 4471") + matrixLine(2, "Part", h, "Qty") + matrixLine(3, "Housing", "Bellweather Ostrander", "4") + matrixLine(4, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"after date page line", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Date", "2026-11-01", "Page 1") + matrixLine(2, "Part", h, "Qty") + matrixLine(3, "Housing", "Bellweather Ostrander", "4") + matrixLine(4, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"second table after blank line", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Qty") + matrixLine(2, "Seal", "3") + "\n" + matrixLine(3, "Part", h, "Qty") + matrixLine(4, "Housing", "Bellweather Ostrander", "4") + matrixLine(5, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"directly after a table", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Qty") + matrixLine(2, "Seal", "3") + matrixLine(3, "Part", h, "Qty") + matrixLine(4, "Housing", "Bellweather Ostrander", "4") + matrixLine(5, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"item header after a table", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Qty") + matrixLine(2, "Seal", "3") + matrixLine(3, "Item", h, "Qty") + matrixLine(4, "Housing", "Bellweather Ostrander", "4") + matrixLine(5, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"after a one-cell title", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\nL1: Bill of materials\n" + matrixLine(2, "Part", h, "Qty") + matrixLine(3, "Housing", "Bellweather Ostrander", "4") + matrixLine(4, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"continuation page", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Supplier", "Qty") + matrixLine(2, "Seal", "Wren Quillfeather", "3") +
			"=== FILE 1 PAGE 2 ===\n" + matrixLine(1, "Part", h, "Qty") + matrixLine(2, "Housing", "Bellweather Ostrander", "4") + matrixLine(3, "Gasket", "Tarquin Oddleigh", "5")
	}},
}

func matrixRaw(t *testing.T, id, text string) (string, error) {
	t.Helper()
	e := newEnv(t)
	grantAll(e, "t1", id)
	var out []confidential.DocRow
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", id, 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		var err error
		out, _, err = p.DocRows([]confidential.DocRow{{Kind: confidential.DocRaw, Text: text}})
		return err
	})
	if err != nil || len(out) == 0 {
		return "", err
	}
	return out[0].Text, nil
}

// The C4 headers: realistic party headers that carry a word outside any closed
// list. They must be protected or refused at every position as well.
var matrixC4Headers = []string{
	"Approved Supplier", "Preferred Vendor", "Supplier 1", "Supplier A", "Supplier Code 2", "Vendor ID 2", "Supplier Location",
	"Supplier Region", "Supplier Tel", "Vendor Email", "Our Supplier", "Supplier Plant", "Vendor Ltd", "Supplier (EU)",
}

func TestPartyHeaderMatrixLeakHalfRawAndLegacyAtEveryPosition(t *testing.T) {
	all := append(append([]string{}, partyHeaderVariants...), matrixC4Headers...)
	for _, pos := range matrixPositions {
		for hi, h := range all {
			text := pos.build(h)
			id := "mx" + strconv.Itoa(hi)
			if out, err := matrixRaw(t, "r"+id, text); err == nil {
				for _, n := range matrixNames {
					if strings.Contains(out, n) {
						t.Errorf("raw / %s / %q: %q was sent: %q", pos.name, h, n, out)
						break
					}
				}
			}
			if out, err := projectLegacy(t, "l"+id, text); err == nil {
				for _, n := range matrixNames {
					if strings.Contains(out, n) {
						t.Errorf("legacy / %s / %q: %q was sent: %q", pos.name, h, n, out)
						break
					}
				}
			}
		}
	}
}

// AMENDMENT 2: a table region with a party word anywhere in it is tainted.
// The raw fallback refuses it. Legacy text tokenizes every cell of it except
// the closed-domain values (countries, quantities, registered process ids), so
// the supplier names are gone, the countries (Greece and Serbia included) and
// registered processes stay, and part names are an accepted utility loss.
func TestPartyHeaderMatrixPreserveHalfRawAndLegacyAtEveryPosition(t *testing.T) {
	rowsOf := func(start int) string {
		return matrixLine(start, "Contact Spring", "Casting", "Ostrander Customer Services", "Norway") +
			matrixLine(start+1, "Owner's Manual Holder", "Machining", "Quillfeather Supplier Holdings", "Greece") +
			matrixLine(start+2, "Authority Plating", "Stamping", "Bellweather Ostrander", "Egypt") +
			matrixLine(start+3, "Customer Specific Coating", "Welding", "Tarquin Oddleigh", "Serbia") +
			matrixLine(start+4, "Designer Hook", "Casting", "Wren Quillfeather", "Vietnam")
	}
	hdr := func(n int) string { return matrixLine(n, "Part", "Process", "Supplier", "Country") }
	builds := map[string]string{
		"first line":             "=== FILE 1 PAGE 1 ===\n" + hdr(1) + rowsOf(2),
		"after quotation no":     "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Quotation", "No. 4471") + hdr(2) + rowsOf(3),
		"after date page line":   "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Date", "2026-11-01", "Page 1") + hdr(2) + rowsOf(3),
		"second table":           "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Qty") + matrixLine(2, "Seal", "3") + "\n" + hdr(3) + rowsOf(4),
		"after a one-cell title": "=== FILE 1 PAGE 1 ===\nL1: Bill of materials\n" + hdr(2) + rowsOf(3),
	}
	keep := []string{"Casting", "Machining", "Stamping", "Welding", "Norway", "Greece", "Egypt", "Serbia", "Vietnam"}
	gone := []string{"Bellweather", "Ostrander", "Tarquin", "Oddleigh", "Quillfeather", "Wren",
		"Contact Spring", "Owner's Manual Holder", "Authority Plating", "Customer Specific Coating", "Designer Hook"}
	i := 0
	for pos, text := range builds {
		i++
		if out, err := matrixRaw(t, "pr"+strconv.Itoa(i), text); err == nil {
			t.Errorf("raw / %s: a tainted region was not refused: %q", pos, out)
		}
		leg, err := projectLegacy(t, "pl"+strconv.Itoa(i), text)
		if err != nil {
			t.Errorf("legacy / %s: %v", pos, err)
			continue
		}
		for _, k := range keep {
			if !strings.Contains(leg, k) {
				t.Errorf("legacy / %s: %q was tokenized or lost: %q", pos, k, leg)
			}
		}
		for _, g := range gone {
			if strings.Contains(leg, g) {
				t.Errorf("legacy / %s: %q was sent: %q", pos, g, leg)
			}
		}
	}
}

// The same headers as the only column of a one-column table.
func TestPartyHeaderMatrixSingleColumnHeaderRawAndLegacy(t *testing.T) {
	for hi, h := range append(append([]string{}, matrixC4Headers...), "Vendor Details", "Suppliers", "Supplier & Contact Country Code") {
		text := "=== FILE 1 PAGE 1 ===\n" + "L1: " + h + "\nL2: Bellweather Ostrander\nL3: Tarquin Oddleigh\n"
		id := "sc" + strconv.Itoa(hi)
		if out, err := matrixRaw(t, "r"+id, text); err == nil {
			for _, n := range matrixNames {
				if strings.Contains(out, n) {
					t.Errorf("raw / single column / %q: %q was sent: %q", h, n, out)
					break
				}
			}
		}
		if out, err := projectLegacy(t, "l"+id, text); err == nil {
			for _, n := range matrixNames {
				if strings.Contains(out, n) {
					t.Errorf("legacy / single column / %q: %q was sent: %q", h, n, out)
					break
				}
			}
		}
	}
}

// A data row that holds a party word taints its region (AMENDMENT 2): raw
// refuses it, legacy keeps the closed-domain values (countries, quantities,
// registered processes) and tokenizes the part names.
func TestPartyHeaderMatrixDataRowsWithAValueCellStayData(t *testing.T) {
	texts := map[string]string{
		"country value": "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Process", "Country") + matrixLine(2, "Contact Spring", "Casting", "Vietnam") + matrixLine(3, "Gasket", "Welding", "Norway"),
		"number value":  "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Qty", "Process") + matrixLine(2, "Owner's Manual Holder", "4", "Machining") + matrixLine(3, "Gasket", "5", "Stamping"),
	}
	keep := map[string][]string{
		"country value": {"Casting", "Vietnam", "Welding", "Norway"},
		"number value":  {"| 4 |", "| 5 |", "Machining", "Stamping"},
	}
	gone := []string{"Contact Spring", "Owner's Manual Holder", "Gasket"}
	i := 0
	for name, text := range texts {
		i++
		if out, err := matrixRaw(t, "dr"+strconv.Itoa(i), text); err == nil {
			t.Errorf("raw / %s: a tainted region was not refused: %q", name, out)
		}
		leg, err := projectLegacy(t, "dl"+strconv.Itoa(i), text)
		if err != nil {
			t.Errorf("legacy / %s: %v", name, err)
			continue
		}
		for _, k := range keep[name] {
			if !strings.Contains(leg, k) {
				t.Errorf("legacy / %s: %q was tokenized or lost: %q", name, k, leg)
			}
		}
		for _, g := range gone {
			if strings.Contains(leg, g) {
				t.Errorf("legacy / %s: %q was sent: %q", name, g, leg)
			}
		}
	}
}

// Greece and Serbia are ISO 3166-1 countries and a closed-domain value now:
// legacy keeps them in a tainted region. The raw fallback refuses the region.
func TestPartyHeaderMatrixISOCountriesSurviveInATaintedLegacyRegion(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Process", "Country") + matrixLine(2, "Contact Spring", "Casting", "Greece") + matrixLine(3, "Gasket", "Welding", "Serbia") + matrixLine(4, "Bolt", "Stamping", "Bulgaria")
	if _, err := matrixRaw(t, "lim1", text); err == nil {
		t.Fatal("expected the tainted region to be refused on the raw fallback")
	}
	out, err := projectLegacy(t, "lim2", text)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"Greece", "Serbia", "Bulgaria"} {
		if !strings.Contains(out, k) {
			t.Errorf("%q was tokenized or lost: %q", k, out)
		}
	}
	if strings.Contains(out, "Contact Spring") {
		t.Errorf("part name sent: %q", out)
	}
}
