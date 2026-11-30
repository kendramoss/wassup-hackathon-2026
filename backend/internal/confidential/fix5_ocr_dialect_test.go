package confidential

import (
	"strings"
	"testing"
)

const ocrTable = "=== FILE 1 PAGE 1 ===\nL1: Supplier | Material\nL2: Jordan Steel | Vietnam Cotton"

func TestOCRDialectKeepsPartyColumnRoles(t *testing.T) {
	for _, role := range []string{"Supplier", "Customer", "Consignee", "Ship to", "Importer of record"} {
		text := strings.Replace(ocrTable, "Supplier", role, 1)
		out, _ := fix4Output(t, text, nil)
		if strings.Contains(out, "Jordan Steel") {
			t.Errorf("%s column value survived: %q", role, out)
		}
		if !strings.Contains(out, "Vietnam Cotton") {
			t.Errorf("%s: the material column was damaged: %q", role, out)
		}
	}
}

func TestOCRDialectTitlesPagesTablesAndRepeatedHeaders(t *testing.T) {
	text := strings.Join([]string{
		"=== FILE 1 PAGE 1 ===",
		"L1: Cordless Drill Model X200 Bill of Materials",
		"L2: Part | Supplier | Material",
		"L3: Motor | Jordan Steel | Vietnam Cotton",
		"L4: Fan | Jordan Steel | Thailand Wool",
		"L5: Final assembly at plant P1 Penang Malaysia",
		"L6: Part | Customer | Origin",
		"L7: Cord | Jordan Steel | Vietnam",
		"=== FILE 1 PAGE 2 ===",
		"L1: Part | Material",
		"L2: Motor | Jordan Steel",
		"=== FILE 2 PAGE 1 ===",
		"L1: Part | Supplier",
		"L2: Motor | Jordan Steel",
	}, "\n")
	out, _ := fix4Output(t, text, nil)
	lines := strings.Split(out, "\n")
	get := func(prefix string) string {
		for _, l := range lines {
			if strings.HasPrefix(l, prefix) {
				return l
			}
		}
		return ""
	}
	if strings.Contains(get("L3: Motor"), "Jordan Steel") || strings.Contains(get("L4: Fan"), "Jordan Steel") || strings.Contains(get("L7: Cord"), "Jordan Steel") {
		t.Fatalf("a party column value survived: %q", out)
	}
	if !strings.Contains(get("L3: Motor"), "Vietnam Cotton") || !strings.Contains(get("L4: Fan"), "Thailand Wool") || !strings.Contains(get("L7: Cord"), "| Vietnam") {
		t.Fatalf("material/origin facts lost: %q", out)
	}
	// page 2 has a Material header only: the same phrase is a descriptor there
	idx := strings.Index(out, "=== FILE 1 PAGE 2 ===")
	page2 := out[idx:strings.Index(out, "=== FILE 2 PAGE 1 ===")]
	if !strings.Contains(page2, "Jordan Steel") {
		t.Fatalf("a header from another page leaked its role into page 2: %q", page2)
	}
	if strings.Contains(out[strings.Index(out, "=== FILE 2 PAGE 1 ==="):], "Jordan Steel") {
		t.Fatalf("file 2 supplier column survived: %q", out)
	}
}

func TestOCRDialectLabelsMissingnessAndUnknownWrappers(t *testing.T) {
	text := strings.Join([]string{
		"=== FILE 1 PAGE 1 ===",
		"L1: Supplier: Jordan Steel",
		"L2: Material: Jordan Steel",
		"L3: Part | Supplier | Material",
		"L4: Motor | (blank) | Vietnam Cotton",
		"L5: Fan | [unclear] | Vietnam Cotton",
		"=== STRANGE WRAPPER 9 ===",
		"NOTE-7: Contact: Tarquin Oddleigh",
	}, "\n")
	out, _ := fix4Output(t, text, nil)
	for _, keep := range []string{"L2: Material: Jordan Steel", "L4: Motor | (blank) | Vietnam Cotton", "L5: Fan | [unclear] | Vietnam Cotton"} {
		if !strings.Contains(out, keep) {
			t.Errorf("lost %q in %q", keep, out)
		}
	}
	if strings.Contains(strings.SplitN(out, "\n", 3)[1], "Jordan Steel") {
		t.Errorf("labelled supplier survived: %q", out)
	}
	if strings.Contains(out, "Oddleigh") {
		t.Errorf("an unknown wrapper exempted a person: %q", out)
	}
}

func TestOCRDialectInventoryOutranksDescriptorShape(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\nL1: Part | Material\nL2: Motor | Vietnam Cotton"
	inv := NewInventory()
	inv.Add(ClassCompany, "Vietnam Cotton")
	out, _ := fix4Output(t, text, inv)
	if strings.Contains(out, "Vietnam Cotton") {
		t.Fatalf("a known private entity kept its descriptor shape: %q", out)
	}
	out, _ = fix4Output(t, text, nil)
	if !strings.Contains(out, "Vietnam Cotton") {
		t.Fatalf("a genuine material was redacted without an inventory: %q", out)
	}
}

func ocrLines(ls ...string) string { return strings.Join(ls, "\n") }

func lineOf(out, prefix string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	return ""
}

func TestOCRDialectAdjacentNonPartyTableResetsRoles(t *testing.T) {
	text := ocrLines("=== FILE 1 PAGE 1 ===", "L1: Part | Supplier", "L2: Motor | Jordan Steel", "L3: Part | Material", "L4: Cord | Vietnam Cotton")
	out, _ := fix4Output(t, text, nil)
	if strings.Contains(lineOf(out, "L2:"), "Jordan Steel") {
		t.Fatalf("the supplier row is no longer protected: %q", out)
	}
	if lineOf(out, "L3:") != "L3: Part | Material" || lineOf(out, "L4:") != "L4: Cord | Vietnam Cotton" {
		t.Fatalf("the following Material table was masked as a supplier column: %q", out)
	}
}

func TestOCRDialectCredibleHeadersResetWithoutSeparatorOrSameColumnCount(t *testing.T) {
	for name, header := range map[string]string{
		"material": "L3: Part | Material", "origin and qty": "L3: Part | Origin | Qty", "hts": "L3: HTS | Country of origin",
		"quantity": "L3: Item | Quantity", "different count": "L3: Part | Qty | Unit cost USD | Material",
	} {
		t.Run(name, func(t *testing.T) {
			cells := strings.Count(header, "|") + 1
			row := "L4: Cord" + strings.Repeat(" | Vietnam Cotton", cells-1)
			out, _ := fix4Output(t, ocrLines("=== FILE 1 PAGE 1 ===", "L1: Part | Supplier", "L2: Motor | Jordan Steel", header, row), nil)
			if strings.Contains(lineOf(out, "L2:"), "Jordan Steel") || lineOf(out, "L3:") != header || lineOf(out, "L4:") != row {
				t.Fatalf("boundary not honoured: %q", out)
			}
		})
	}
}

func TestOCRDialectArbitraryRowsNeverResetTheSupplierColumn(t *testing.T) {
	text := ocrLines("=== FILE 1 PAGE 1 ===", "L1: Part | Supplier",
		"L2: Motor | Jordan Steel", "L3: Cord | Vietnam Cotton", "L4: Gear | Wool Mill", "L5: Fan | Quartz Ridge", "L6: Plug | Origin Works")
	out, _ := fix4Output(t, text, nil)
	for _, l := range []string{"L2:", "L3:", "L4:", "L5:", "L6:"} {
		row := lineOf(out, l)
		if strings.Contains(row, "Jordan Steel") || strings.Contains(row, "Vietnam Cotton") || strings.Contains(row, "Wool Mill") || strings.Contains(row, "Quartz Ridge") || strings.Contains(row, "Origin Works") {
			t.Errorf("a private supplier row escaped: %q", row)
		}
	}
}

func TestOCRDialectRepeatedPartyHeaderReactivatesAfterAReset(t *testing.T) {
	text := ocrLines("=== FILE 1 PAGE 1 ===", "L1: Part | Supplier", "L2: Motor | Jordan Steel", "L3: Part | Material", "L4: Cord | Vietnam Cotton",
		"L5: Part | Customer", "L6: Fan | Jordan Steel", "L7: Plug | Vietnam Cotton",
		"=== FILE 1 PAGE 2 ===", "L1: Part | Origin", "L2: Fan | Vietnam", "=== FILE 2 PAGE 1 ===", "L1: Part | Consignee", "L2: Fan | Jordan Steel")
	out, _ := fix4Output(t, text, nil)
	if lineOf(out, "L4:") != "L4: Cord | Vietnam Cotton" || strings.Contains(lineOf(out, "L6:"), "Jordan Steel") || strings.Contains(lineOf(out, "L7:"), "Vietnam Cotton") {
		t.Fatalf("roles not reactivated correctly: %q", out)
	}
	if !strings.Contains(out, "L2: Fan | Vietnam\n") || strings.Contains(out[strings.Index(out, "=== FILE 2"):], "Jordan Steel") {
		t.Fatalf("page/file handling: %q", out)
	}
}

// Data-bearing characters must never be normalised away to authorise ending a
// party column: only case, spacing and a few format marks are ignored.
func TestOCRDialectDataRowsNeverBecomeResetHeaders(t *testing.T) {
	rows := []string{
		"Item 7 | Source 19", "Item7 | Source19", "Part 2 | Origin 3", "Item ™ | Source", "Mäterial | Origin", "Item ① | Source",
		"Part* | Material", "Item # | Source", "Item 7 | Source", "Item | Source 19", "Qty 5 | Unit 2", "Part | Material 2", "Item é | Source",
	}
	for _, row := range rows {
		t.Run(row, func(t *testing.T) {
			text := ocrLines("=== FILE 1 PAGE 1 ===", "L1: Part | Supplier", "L2: Motor | Quartz Ridge", "L3: "+row, "L4: Cord | Jordan Steel", "L5: Fan | Thailand Wool")
			out, _ := fix4Output(t, text, nil)
			for _, l := range []string{"L2:", "L4:", "L5:"} {
				got := lineOf(out, l)
				if strings.Contains(got, "Quartz Ridge") || strings.Contains(got, "Jordan Steel") || strings.Contains(got, "Thailand Wool") {
					t.Fatalf("a data row ended the supplier column: %q", out)
				}
			}
		})
	}
}

func TestOCRDialectHeaderGrammarAcceptsOnlyFormatPunctuation(t *testing.T) {
	for _, header := range []string{"Part | Material", "PART | MATERIAL", "part_name | country-of-origin", "Part Name: | Qty.", "Unit cost (USD) | Qty", "Item / Description | Origin", "  Part  |  Material  "} {
		out, _ := fix4Output(t, ocrLines("=== FILE 1 PAGE 1 ===", "L1: Part | Supplier", "L2: Motor | Quartz Ridge", "L3: "+header, "L4: Cord | Vietnam Cotton"), nil)
		if lineOf(out, "L4:") != "L4: Cord | Vietnam Cotton" || strings.Contains(lineOf(out, "L2:"), "Quartz Ridge") {
			t.Errorf("header %q not honoured: %q", header, out)
		}
	}
}

func TestOCRStackedTableWithUnknownHeadersGetsItsOwnPartyColumn(t *testing.T) {
	text := strings.Join([]string{
		"=== FILE 1 PAGE 1 ===",
		"L1: Part | Supplier | Country",
		"L2: Motor | Quillfeather | Vietnam",
		"L3: Part | Qty | Process | Unit price USD | Vendor | Lead time days | Country",
		"L4: Fan | 4 | Injection moulding | 1.5 | Hallowell Brightwater | 12 | China",
	}, "\n")
	out, _ := fix4Output(t, text, nil)
	if strings.Contains(out, "Quillfeather") || strings.Contains(out, "Hallowell") || strings.Contains(out, "Brightwater") {
		t.Fatalf("party value survived: %q", out)
	}
	for _, keep := range []string{"L3: Part | Qty | Process | Unit price USD | Vendor | Lead time days | Country", "| 4 | Injection moulding | 1.5 |", "| 12 | China"} {
		if !strings.Contains(out, keep) {
			t.Errorf("fact %q lost: %q", keep, out)
		}
	}
}

func TestOCRPartyWordRowCannotRedefineRoles(t *testing.T) {
	text := "=== FILE 1 PAGE 1 ===\nL1: Part | Supplier | Country\nL2: Motor | Quillfeather | Vietnam\nL3: Zeta | Customer | Thailand\nL4: Cord | Zorbexa | Thailand"
	out, _ := fix4Output(t, text, nil)
	if strings.Contains(out, "Quillfeather") || strings.Contains(out, "Zorbexa") {
		t.Fatalf("a data row redefined the party column: %q", out)
	}
}
