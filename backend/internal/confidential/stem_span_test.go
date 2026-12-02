package confidential

import "testing"

// #1209: a party stem that spans words only by accident is not a party word;
// a stem split into fragments still is.
func TestStemCellIgnoresAccidentalWordSpans(t *testing.T) {
	for _, c := range []string{"manufacture roller clamps", "make room for the lid", "sold together", "designed by hand", "Power supply switch"} {
		if stemCell(c) {
			t.Errorf("%q read as a party word", c)
		}
	}
	for _, c := range []string{"Supplier", "Sup plier", "S u p p l i e r Details", "Vend or Details", "Sup pliers", "Sup plierName", "Sold to", "Signed by", "Prepared by", "Ship to", "Full name", "Acme Manufacturer Ltd", "sub sup plier"} {
		if !stemCell(c) {
			t.Errorf("%q not read as a party word", c)
		}
	}
}
