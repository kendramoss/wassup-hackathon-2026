package confidential

import (
	"strings"
	"testing"
)

func TestTask5TradeDocumentRolesRedactCountryMaterialNames(t *testing.T) {
	labels := []string{"Sold to", "Ship to", "Bill to", "Notify party", "Importer of record", "sold_to", "SHIP TO", "Bill To Name"}
	for _, label := range labels {
		for _, sep := range []string{": ", " = ", "="} {
			text := label + sep + "Jordan Steel\nOrigin: Vietnam Cotton Fabric"
			out, _ := fix4Output(t, text, nil)
			if strings.Contains(out, "Jordan Steel") {
				t.Errorf("%q kept the party name: %q", label+sep, out)
			}
			if !strings.Contains(out, "Vietnam Cotton Fabric") {
				t.Errorf("%q destroyed the origin descriptor: %q", label+sep, out)
			}
		}
	}
}

func TestTask5TwoCellProseIsNotATable(t *testing.T) {
	text := "Customer, please see the notes below\nVietnam cotton fabric from Thailand is dyed in Mexico under 5208.11\nSecond line"
	out, _ := fix4Output(t, text, nil)
	for _, keep := range []string{"Vietnam cotton fabric from Thailand is dyed in Mexico under 5208.11", "Second line"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("prose line %q was treated as a party column: %q", keep, out)
		}
	}
}

func TestTask5MarkdownSeparatorCellsStayIntact(t *testing.T) {
	text := "| customer | material |\n|---|---|\n| Jordan Steel | Vietnam Cotton |\n|:--|--:|\n"
	out, _ := fix4Output(t, text, nil)
	if !strings.Contains(out, "|---|---|") || !strings.Contains(out, "|:--|--:|") {
		t.Fatalf("separator cells were redacted: %q", out)
	}
	if strings.Contains(out, "Jordan Steel") || !strings.Contains(out, "Vietnam Cotton") {
		t.Fatalf("party/material handling regressed: %q", out)
	}
}

func TestTask5HTMLTableCellsUseHeaderRoles(t *testing.T) {
	text := "<table><tr><th>Customer</th><th>Material</th></tr><tr><td>Jordan Steel</td><td>Vietnam Cotton</td></tr></table>"
	out, _ := fix4Output(t, text, nil)
	if strings.Contains(out, "Jordan Steel") || !strings.Contains(out, "Vietnam Cotton") {
		t.Fatalf("html cell roles: %q", out)
	}
	if !strings.Contains(out, "<td>") || !strings.Contains(out, "</table>") {
		t.Fatalf("markup was damaged: %q", out)
	}
	merged := "<table><tr><th colspan=2>Customer</th><th>Material</th></tr><tr><td>Jordan Steel</td><td>x</td><td>Vietnam Cotton</td></tr></table>"
	if _, err := NewDetector(NewNER()).Detect(t.Context(), merged, nil); err == nil {
		t.Log("merged-cell tables are not column-mapped; names still use the recognizer path")
	}
}

func TestTask5EqualsLabelledDescriptorsStayLegalFacts(t *testing.T) {
	for _, text := range []string{"material=Vietnam Cotton Fabric", "origin = Thailand Wool Yarn"} {
		out, spans := fix4Output(t, text, nil)
		if out != text || len(spans) != 0 {
			t.Errorf("descriptor changed: %q -> %q", text, out)
		}
	}
}
