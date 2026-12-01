package bom

import "testing"

func TestReadFactsKeepsLabelledValuesRowsAndMissingness(t *testing.T) {
	rows := [][]string{
		{"Title row"},
		{"Part", "Country", "Qty", "Unit", "Unit cost", "HTS", "Annual units", "Unit price"},
		{"Housing", "Vietnam", "4", "pcs", "2.50", "8467.21.0030", "100", "10"},
		{"Gearbox", "China", "n/a", "kg", "", "x", "", ""},
	}
	nums := []int{1, 5, 6, 8}
	h := FindHeader(rows)
	if h != 1 {
		t.Fatalf("header %d", h)
	}
	f := ReadFacts(rows[h:], nums[h:])
	if f.Money.HTS != "8467.21.0030" || f.Money.AnnualImportValueUSD != 1000 {
		t.Fatalf("money %+v", f.Money)
	}
	if len(f.Parts) != 2 || f.Parts[0].Row != 6 || f.Parts[1].Row != 8 || f.Parts[0].Unit != "pcs" || f.Parts[0].Qty != "4" {
		t.Fatalf("parts %+v", f.Parts)
	}
	g := f.Parts[1]
	if len(g.Unclear) != 2 || g.Unclear[0] != "qty" || len(g.Missing) != 1 || g.Missing[0] != "unit_cost" {
		t.Fatalf("gearbox %+v", g)
	}
	if f.Labels["unit_cost"] != "Unit cost" {
		t.Fatalf("labels %v", f.Labels)
	}
}

func TestFindHeaderIgnoresSheetsWithoutPartAndCountry(t *testing.T) {
	if FindHeader([][]string{{"Thing", "Place"}, {"a", "b"}}) != -1 {
		t.Fatal("recognised an unlabelled table")
	}
}
