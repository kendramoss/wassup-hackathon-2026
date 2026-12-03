package confidential

import "testing"

func TestDropPartyDetails(t *testing.T) {
	for _, c := range []struct {
		name, in, want string
		ok             bool
	}{
		{"csv supplier column", "Part,Supplier,Qty\nHousing,Bellweather Ostrander,4\n", "Part,Qty\nHousing,4\n", true},
		{"pipe contact column", "Part | Contact email | Country\nHousing | a@b.example | China\n", "Part | Country\nHousing | China\n", true},
		{"ocr rows", "=== FILE 1 PAGE 1 ===\nL1: Part | Vendor | Qty\nL2: Gasket | Tarquin Oddleigh | 5\n", "=== FILE 1 PAGE 1 ===\nL1: Part | Qty\nL2: Gasket | 5\n", true},
		{"party word in a body row", "Part | Qty\nSupplier | Bellweather Ostrander\n", "", false},
		{"ragged row", "Part,Supplier,Qty\nHousing,\"Acme, Inc\",4\n", "", false},
		{"continuation without its header", "Part | Supplier | Qty\nSeal | Wren Quillfeather | 3\n\nGasket | Tarquin Oddleigh | 5\n", "", false},
		{"one-cell label over a table", "Suppliers\nPart | Qty\nHousing | 4\n", "", false},
		{"a lone line is not a header", "- lens: made at Brightway suppliers, China\n", "", false},
	} {
		got, dropped, ok := dropPartyDetails(c.in)
		if ok != c.ok || ok && (got != c.want || !dropped) {
			t.Errorf("%s: got %q dropped=%v ok=%v, want %q ok=%v", c.name, got, dropped, ok, c.want, c.ok)
		}
	}
}

func TestACommaSentenceIsNotATableRow(t *testing.T) {
	if tabularLine("The supplier's bill of materials with values, and the good's FOB price") {
		t.Error("a sentence with a comma and a clause read as a table row")
	}
	if !tabularLine("Housing, Supplier, 4") {
		t.Error("a csv row was read as prose")
	}
}
