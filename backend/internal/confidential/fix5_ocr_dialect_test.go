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
