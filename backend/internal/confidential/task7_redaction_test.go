package confidential

import (
	"strings"
	"testing"
)

func TestTask7ObservedTechnicalLegalPhrasesSurvive(t *testing.T) {
	cases := map[string][]string{
		"The Explanatory Notes (ENs) of the Harmonized System provide guidance on classification.":              {"Explanatory Notes"},
		"The Explanatory Notes to heading 8536 state the rule.":                                                 {"Explanatory Notes"},
		"The product is a lamp holder and socket set used with a Carbon Filtration and Water Treatment system.": {"Water Treatment"},
		"The unit combines Carbon Filtration with UV-C LED Technology.":                                         {"UV-C LED Technology"},
		"Carbon Filter Holder Set for Water Treatment Systems.":                                                 {"Water Treatment Systems"},
		"It uses ＵＶ-Ｃ LED Technology for purification.":                                                         {"ＵＶ-Ｃ LED Technology"},
	}
	for text, keep := range cases {
		out, _ := fix4Output(t, text, nil)
		for _, k := range keep {
			if !strings.Contains(out, k) {
				t.Errorf("%q lost %q: %q", text, k, out)
			}
		}
	}
}

func TestTask7PrivateNamesWithTechnicalWordsStayRedacted(t *testing.T) {
	for _, text := range []string{
		"The unit combines Carbon Filtration with Marlowe Hartwell Water Treatment.",
		"The unit combines Carbon Filtration with Kestrel Voss UV-C LED Technology.",
		"Contact Water Treatment Systems Ltd about the order.",
		"Contact: Explanatory Notes",
		"Contact Water Treatment today.",
		"Primary Supplier: Water Treatment Systems",
		"Supplier: Water Treatment",
		"Supplier = UV-C LED Technology",
	} {
		out, _ := fix4Output(t, text, nil)
		if out == text {
			t.Errorf("private/party text was preserved: %q", text)
		}
	}
}

func TestTask7QualifiedPartyRoles(t *testing.T) {
	for _, tc := range []struct{ label, value, secret string }{
		{"Primary Supplier", "Hartwell Filtration", "Hartwell"},
		{"Alternate Supplier", "Kestrel Voss Water Treatment", "Kestrel"},
		{"Alternative Supplier", "Orrin Vale LED Technology", "Orrin"},
		{"Secondary Vendor", "Orrin Vale Systems", "Orrin"},
		{"Primary Contact", "Nell Brandt", "Brandt"},
	} {
		for _, form := range []string{"%s: %s", "%s = %s", "%s=%s"} {
			text := strings.Replace(strings.Replace(form, "%s", tc.label, 1), "%s", tc.value, 1)
			out, _ := fix4Output(t, text, nil)
			if strings.Contains(out, tc.secret) {
				t.Errorf("%q kept %q: %q", text, tc.secret, out)
			}
		}
	}
	html := "<table><tr><th>Item</th><th>Primary Supplier</th><th>Alternate Supplier</th></tr><tr><td>bolt</td><td>Hartwell Filtration</td><td>Orrin Systems</td></tr></table>"
	out, _ := fix4Output(t, html, nil)
	if strings.Contains(out, "Hartwell") || strings.Contains(out, "Orrin") {
		t.Errorf("html qualified header ignored: %q", out)
	}
	ocr := "L1: Item | Primary Supplier | Alternate Supplier\nL2: bolt | Hartwell Filtration | Orrin Systems\n"
	out, _ = fix4Output(t, ocr, nil)
	if strings.Contains(out, "Hartwell") || strings.Contains(out, "Orrin") {
		t.Errorf("ocr qualified header ignored: %q", out)
	}
}

func TestTask7QualifiedRoleNegatives(t *testing.T) {
	for _, label := range []string{"Primary", "Primary Name", "Tertiary Supplier", "Primary Material", "Primary Country", "Primary Product", "Preferred Origin", "Primary Input Components"} {
		if _, ok := partyRole(label); ok {
			t.Errorf("%q must not be a party role", label)
		}
	}
	if _, ok := partyRole("Primary Supplier"); !ok {
		t.Error("closed qualifier before supplier is a role")
	}
	if _, ok := partyRole("Supplier"); !ok {
		t.Error("exact role lost")
	}
	if c, _ := partyRole("alternate_supplier_name"); c != ClassCompany {
		t.Error("compound role form lost")
	}
	if _, ok := partyRole("Primary Primary Supplier"); ok {
		t.Error("stacked qualifiers accepted")
	}
	// no delimiter: no role
	out, _ := fix4Output(t, "Primary Supplier Water Treatment", nil)
	if !strings.Contains(out, "Water Treatment") {
		t.Errorf("no-delimiter text became a role: %q", out)
	}
	out, _ = fix4Output(t, "Primary Material: Vietnam Cotton Fabric\nPrimary Country: Vietnam", nil)
	if !strings.Contains(out, "Vietnam Cotton Fabric") {
		t.Errorf("material heading became a party role: %q", out)
	}
}

func TestTask7InventoryAndSuffixWinOverTechnicalPhrase(t *testing.T) {
	inv := NewInventory()
	inv.Add(ClassCompany, "Water Treatment")
	out, _ := fix4Output(t, "Carbon Filtration and Water Treatment systems.", inv)
	if strings.Contains(out, "Water Treatment") {
		t.Errorf("inventory lost to preservation: %q", out)
	}
	out, _ = fix4Output(t, "We use Water Treatment Systems Inc for service.", nil)
	if strings.Contains(out, "Water Treatment Systems Inc") {
		t.Errorf("suffix company kept: %q", out)
	}
	// a cue in another sentence does not matter either way
	out, _ = fix4Output(t, "Contact the office. We use Carbon Filtration with UV-C LED Technology.", nil)
	if !strings.Contains(out, "UV-C LED Technology") {
		t.Errorf("cue in another sentence blocked preservation: %q", out)
	}
}

func TestTask7IdentifiersNeverGetTechnicalExemption(t *testing.T) {
	out, _ := fix4Output(t, "Water Treatment contact: jane.doe@example.com, Carbon Filtration order 4500123456", nil)
	if strings.Contains(out, "jane.doe@example.com") {
		t.Errorf("email kept: %q", out)
	}
}

func TestTask7TechnicalTokenization(t *testing.T) {
	for _, s := range []string{"UV-C LED Technology", "uv-c led technology", "Water Treatment", "Explanatory Notes", "Holder Set", "Carbon Filtration"} {
		if !technicalDescriptor(s) {
			t.Errorf("%q should be technical", s)
		}
	}
	for _, s := range []string{"UV-C Marlowe", "UV-X LED Technology", "Water", "LED", "Notes", "Explanatory", "Hartwell Water Treatment", "UVC Hartwell Technology", "Wat\u200ber Treatment"} {
		if technicalDescriptor(s) {
			t.Errorf("%q should not be technical", s)
		}
	}
	long := strings.Repeat("Water Treatment ", 20)
	if technicalDescriptor(long) {
		t.Error("unbounded phrase accepted")
	}
}
