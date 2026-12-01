package confidential

import "testing"

func TestCompoundPartyHeaders(t *testing.T) {
	party := map[string]Class{
		"Process Supplier": ClassCompany, "Item / Vendor": ClassCompany, "Part_Supplier_Name": ClassCompany, "Contact Person": ClassPerson,
		"Material Customer": ClassCompany, "Supplier contact": ClassPerson,
	}
	for label, want := range party {
		if got, ok := partyRole(label); !ok || got != want {
			t.Errorf("%q = %v %v, want %v", label, got, ok, want)
		}
	}
	for _, label := range []string{"Supplier Country", "Supplier Origin", "Part Origin", "Process", "Part Number", "Contact Country", "Supplier Contact Customer", "Material Notes Cost Supplier", "Supplier Quillfeather", "HTS Supplier", "Vendor Code", "Supplier ID"} {
		if got, ok := partyRole(label); ok {
			t.Errorf("%q must not be a party column, got %v", label, got)
		}
	}
}
