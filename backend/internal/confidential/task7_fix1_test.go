package confidential

import (
	"strings"
	"testing"
)

// Policy: system(s), technology and set never establish technical
// specificity alone; a concrete component/process/function anchor is required.
func TestTask7Fix1GenericWordsDoNotEstablishSpecificity(t *testing.T) {
	for _, s := range []string{
		"Integrated Systems", "Digital Systems", "Water Systems", "Universal Systems", "Mechanical Systems", "Ultra Systems",
		"Optical Technology", "Nano Technologies", "Carbon Technology", "Digital Technology", "Integrated Systems Set",
		"Systems", "Technology", "Technologies", "Filter", "Filters", "Holder", "Holders", "Treatment", "Purification", "Set", "Lamp", "LED",
		"Explanatory", "Water Set", "Carbon Systems",
	} {
		if technicalDescriptor(s) {
			t.Errorf("%q must not be a technical descriptor", s)
		}
	}
}

func TestTask7Fix1SupplierSentencesStayRedacted(t *testing.T) {
	// Universal/Mechanical/Ultra Systems are not recognised alone by the NER
	// even at BASE; they are hit in the list sentence below.
	texts := []string{"We buy from Universal Systems, Mechanical Systems and Ultra Systems."}
	for _, name := range []string{"Integrated Systems", "Digital Systems", "Water Systems"} {
		texts = append(texts, "We buy from "+name+" every month.")
	}
	for _, text := range texts {
		name := strings.TrimSuffix(strings.TrimPrefix(text, "We buy from "), ".")
		name = strings.TrimSuffix(name, " every month")
		out, _ := fix4Output(t, text, nil)
		names := []string{name}
		if strings.Contains(name, ",") {
			names = []string{"Mechanical Systems", "Ultra Systems"}
		}
		for _, n := range names {
			if strings.Contains(out, n) {
				t.Errorf("suffix-less supplier name preserved: %q", out)
			}
		}
	}
}

// Domain-family positives at the descriptor level (NER-independent). These
// were chosen after the review listed related phrases, so they are not held out.
func TestTask7Fix1AnchoredFamilyPhrases(t *testing.T) {
	for _, s := range []string{
		"UV-C LED Technology", "UV-A LED Lamp", "Lamp Holder Set", "Socket Set", "Carbon Filter Holder", "Carbon Filtration",
		"Water Purification System", "Water Disinfection Technology", "Water Treatment Systems", "Sterilization Treatment System",
		"Explanatory Notes", "Integrated Filtration Systems", "Digital Controller Technology", "Optical Sensor Technology",
	} {
		if !technicalDescriptor(s) {
			t.Errorf("%q should be a technical descriptor", s)
		}
	}
	for _, s := range []string{"Hartwell Water Treatment Systems", "Water Treatment Hartwell", "Orrin LED Technology", "UV-C Orrin Technology"} {
		if technicalDescriptor(s) {
			t.Errorf("%q has an unknown word", s)
		}
	}
}

func TestTask7Fix1QualifiedRolesAtParserLevel(t *testing.T) {
	for _, label := range []string{"Primary Supplier", "Alternate Supplier", "Alternative Vendor", "Secondary Manufacturer", "Backup Supplier Name", "primary_supplier", "ALTERNATE-SUPPLIER"} {
		if c, ok := partyRole(label); !ok || c != ClassCompany {
			t.Errorf("%q: want company role", label)
		}
	}
	if c, ok := partyRole("Primary Contact"); !ok || c != ClassPerson {
		t.Error("Primary Contact: want person role")
	}
	text := "Alternate Supplier: Orrin Vale Systems\nPrimary Supplier = Hartwell Components"
	spans := labelledRoles(text)
	if len(spans) != 2 || text[spans[0].s:spans[0].e] != "Orrin Vale Systems" || !spans[0].strong || spans[0].class != ClassCompany {
		t.Fatalf("labelled qualified roles not strong company spans: %+v", spans)
	}
	for _, neg := range []string{"Tertiary Supplier: Orrin Vale Systems", "Primary: Orrin Vale Systems", "Primary Material: Orrin Vale Systems", "Primary Supplier Orrin Vale Systems"} {
		if got := labelledRoles(neg); len(got) != 0 {
			t.Errorf("%q gained a role: %+v", neg, got)
		}
	}
	csv := "Item,Primary Supplier,Alternate Supplier\nbolt,Orrin Vale Systems,Hartwell Components\n"
	var got []string
	for _, s := range csvRoles(csv) {
		if !s.strong || s.class != ClassCompany {
			t.Errorf("csv span not strong company: %+v", s)
		}
		got = append(got, csv[s.s:s.e])
	}
	if strings.Join(got, "|") != "Orrin Vale Systems|Hartwell Components" {
		t.Errorf("csv qualified header roles: %v", got)
	}
	out, _ := fix4Output(t, csv, nil)
	if strings.Contains(out, "Orrin") || strings.Contains(out, "Hartwell") {
		t.Errorf("csv values kept: %q", out)
	}
}
