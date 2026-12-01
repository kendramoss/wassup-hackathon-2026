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

// The data-cell names of a Supplier column stay tokenized whole at every
// position, and the part, process and country values of the same table are
// preserved. The raw fallback accepts such a table.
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
	keep := []string{"Contact Spring", "Owner's Manual Holder", "Authority Plating", "Customer Specific Coating", "Designer Hook",
		"Casting", "Machining", "Stamping", "Welding", "Norway", "Greece", "Egypt", "Serbia", "Vietnam"}
	gone := []string{"Bellweather", "Ostrander", "Tarquin", "Oddleigh", "Quillfeather", "Wren"}
	rawRows := func(start int) string {
		return matrixLine(start, "Contact Spring", "Casting", "Ostrander Customer Services", "Norway") +
			matrixLine(start+1, "Owner's Manual Holder", "Machining", "Quillfeather Supplier Holdings", "Japan") +
			matrixLine(start+2, "Authority Plating", "Stamping", "Bellweather Ostrander", "Egypt") +
			matrixLine(start+3, "Customer Specific Coating", "Welding", "Tarquin Oddleigh", "Spain") +
			matrixLine(start+4, "Designer Hook", "Casting", "Wren Quillfeather", "Vietnam")
	}
	rawBuilds := map[string]string{}
	for k, v := range builds {
		rawBuilds[k] = strings.ReplaceAll(strings.ReplaceAll(v, "Greece", "Japan"), "Serbia", "Spain")
	}
	_ = rawRows
	check := func(t *testing.T, side, pos, out string) {
		t.Helper()
		for _, k := range keep {
			if !strings.Contains(out, k) {
				t.Errorf("%s / %s: %q was tokenized or lost: %q", side, pos, k, out)
			}
		}
		for _, g := range gone {
			if strings.Contains(out, g) {
				t.Errorf("%s / %s: supplier fragment %q was sent: %q", side, pos, g, out)
			}
		}
	}
	i := 0
	for pos, text := range builds {
		i++
		raw, err := matrixRaw(t, "pr"+strconv.Itoa(i), rawBuilds[pos])
		if err != nil {
			t.Errorf("raw / %s: a table whose only party words are in the preserve set was refused: %v", pos, err)
		} else {
			rawKeep := strings.NewReplacer("Greece", "Japan", "Serbia", "Spain")
			for _, k := range keep {
				if k2 := rawKeep.Replace(k); !strings.Contains(raw, k2) {
					t.Errorf("raw / %s: %q was tokenized or lost: %q", pos, k2, raw)
				}
			}
			for _, g := range gone {
				if strings.Contains(raw, g) {
					t.Errorf("raw / %s: supplier fragment %q was sent: %q", pos, g, raw)
				}
			}
		}
		leg, err := projectLegacy(t, "pl"+strconv.Itoa(i), text)
		if err != nil {
			t.Errorf("legacy / %s: %v", pos, err)
		} else {
			check(t, "legacy", pos, leg)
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

// Data rows that hold a party word and a value cell never set a role: they sit
// directly under a header row without a party column and stay readable, on the
// raw fallback (accepted) and the legacy text.
func TestPartyHeaderMatrixDataRowsWithAValueCellStayData(t *testing.T) {
	texts := map[string]string{
		"country value": "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Process", "Country") + matrixLine(2, "Contact Spring", "Casting", "Vietnam") + matrixLine(3, "Gasket", "Welding", "Norway"),
		"number value":  "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Qty", "Process") + matrixLine(2, "Owner's Manual Holder", "4", "Machining") + matrixLine(3, "Gasket", "5", "Stamping"),
	}
	keep := map[string][]string{
		"country value": {"Contact Spring", "Casting", "Vietnam", "Gasket", "Welding", "Norway"},
		"number value":  {"Owner's Manual Holder", "Machining", "Gasket", "Stamping"},
	}
	i := 0
	for name, text := range texts {
		i++
		raw, err := matrixRaw(t, "dr"+strconv.Itoa(i), text)
		if err != nil {
			t.Errorf("raw / %s: refused: %v", name, err)
		} else {
			for _, k := range keep[name] {
				if !strings.Contains(raw, k) {
					t.Errorf("raw / %s: %q was tokenized or lost: %q", name, k, raw)
				}
			}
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
	}
}

// The exact limit of the amendment: the closed country validator is the
// website's picker table, which does not hold Greece or Serbia. A raw fallback
// table whose party-word row carries only such a country has no value cell, is
// ambiguous, and is refused (the safe direction). Pinned so the cost is visible.
func TestPartyHeaderMatrixRawRefusesAPartyWordRowWhoseOnlyValueIsNotInTheClosedCountryTable(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Process", "Country") + matrixLine(2, "Contact Spring", "Casting", "Greece")
	if _, err := matrixRaw(t, "lim1", text); err == nil {
		t.Fatal("expected the ambiguous row to be refused on the raw fallback")
	}
	if out, err := projectLegacy(t, "lim2", text); err != nil || !strings.Contains(out, "Contact Spring") || !strings.Contains(out, "Greece") {
		t.Fatalf("legacy text keeps the row: %v %q", err, out)
	}
}
