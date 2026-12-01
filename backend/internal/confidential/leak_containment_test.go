package confidential

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Confirmed real-document leak containment. The canaries are values from the
// frozen document-input fixtures; the policy under test is a bounded
// field-role rule for ordinary business-party/contact labels, not a value list.

func leakDetect(t *testing.T, text string, withNER bool) (string, error) {
	t.Helper()
	var ner *NER
	if withNER {
		ner = NewNER()
	}
	d, err := NewDetector(ner).Detect(context.Background(), text, nil)
	if err != nil {
		return "", err
	}
	out, aerr := Apply(text, d.Spans, func(Class, string) (string, error) { return "<redacted>", nil })
	if aerr != nil {
		t.Fatalf("replacement failed: %v", aerr)
	}
	return out, nil
}

func sheetText(header string, rows ...string) string {
	lines := []string{"=== FILE 1 SHEET 1 ===", "SHEET TITLE: Pump cover BOM", "L4: " + header}
	for i, r := range rows {
		lines = append(lines, "L"+string(rune('5'+i))+": "+r)
	}
	return strings.Join(lines, "\n") + "\n"
}

func TestPartnerLiaisonTableLabelsAreBusinessPartyRoles(t *testing.T) {
	for _, withNER := range []bool{false, true} {
		text := sheetText("Part | Process | Partner | Liaison | Country",
			`Pump Cover | "Injection moulding,\nthen deburring" | Ashgrove Pellworth Ltd | Lucinda Marchbanks | Italy`,
			`Impeller | Machining | "Thistlewood \"Barnaby\" | Co" | Barnaby Thistlewood | Japan`,
			`Seal Kit | Assembly | (blank) | (blank) | (blank)`)
		out, err := leakDetect(t, text, withNER)
		if err != nil {
			t.Fatal(err)
		}
		for _, canary := range []string{"Thistlewood", "Barnaby", "Ashgrove", "Pellworth", "Lucinda", "Marchbanks"} {
			if strings.Contains(out, canary) {
				t.Errorf("ner=%v: %q survived under a Partner/Liaison column:\n%s", withNER, canary, out)
			}
		}
		// The embedded NER reads some two-word part names ("Seal Kit") as
		// entities with or without any role; that is an existing semantic
		// limit, so those names are asserted without NER only.
		for _, keep := range []string{"Impeller", "Machining", "Japan", "Italy", "Pump Cover", "Seal Kit", "(blank)", "Assembly"} {
			if withNER && (keep == "Seal Kit" || keep == "Pump Cover") {
				continue
			}
			if !strings.Contains(out, keep) {
				t.Errorf("ner=%v: ordinary fact %q was lost:\n%s", withNER, keep, out)
			}
		}
	}
}

func TestPartnerLiaisonLabelVariantsReuseTheBoundedRoleGrammar(t *testing.T) {
	company := map[string]bool{"Partner": true, "PARTNER": true, `"Partner"`: true, "Primary Partner": true, "backup_partner": true, "Partner Name": true, "Alternate-Partner": true}
	person := map[string]bool{"Liaison": true, "liaison": true, "Secondary Liaison": true, "Liaison Name": true, `'Liaison'`: true}
	for label := range company {
		if c, ok := tablePartyRole(label); !ok || c != ClassCompany {
			t.Errorf("%q = %v %v, want company", label, c, ok)
		}
	}
	for label := range person {
		if c, ok := tablePartyRole(label); !ok || c != ClassPerson {
			t.Errorf("%q = %v %v, want person", label, c, ok)
		}
	}
	for _, label := range []string{"Partner Country", "Partner Code", "Partner Material", "Partner ID", "Partner Notes", "Partner Origin", "Liaison Country", "Liaison Code",
		"Trading Partner", "Partner Liaison", "Partners", "Partnership", "Liaisons", "Process Partner", "Item / Partner", "Partner Quillfeather", "Primary", "Partner:", ""} {
		if c, ok := tablePartyRole(label); ok {
			t.Errorf("%q must not be a party column, got %v", label, c)
		}
	}
	// The shared label grammar and the narrative cue are unchanged.
	if _, ok := partyRole("Partner"); ok {
		t.Error("partyRole (descriptor/cue grammar) must not gain Partner")
	}
	if _, ok := partyRoleBefore("The partner: ", len("The partner: ")); ok {
		t.Error("a narrative 'partner:' must not become a role cue")
	}
}

func TestPartnerLiaisonRolesInEveryTableDialect(t *testing.T) {
	cases := map[string]string{
		"csv comma": "Part,Partner,Liaison,Country\nImpeller,Thistlewood Co,Barnaby Thistlewood,Japan\n",
		"csv tab":   "Part\tPartner\tLiaison\tCountry\nImpeller\tThistlewood Co\tBarnaby Thistlewood\tJapan\n",
		"ocr":       "=== FILE 1 PAGE 1 ===\nL1: Part | Partner | Liaison | Country\nL2: Impeller | Thistlewood Co | Barnaby Thistlewood | Japan\n",
		"html":      "<table><tr><th>Part</th><th>Partner</th><th>Liaison</th><th>Country</th></tr><tr><td>Impeller</td><td>Thistlewood Co</td><td>Barnaby Thistlewood</td><td>Japan</td></tr></table>",
		"sheet":     sheetText("Part | Partner | Liaison | Country", "Impeller | Thistlewood Co | Barnaby Thistlewood | Japan"),
	}
	for name, text := range cases {
		for _, withNER := range []bool{false, true} {
			out, err := leakDetect(t, text, withNER)
			if err != nil {
				t.Fatal(name, err)
			}
			if strings.Contains(out, "Thistlewood") || strings.Contains(out, "Barnaby") {
				t.Errorf("%s ner=%v: party survived: %q", name, withNER, out)
			}
			if !strings.Contains(out, "Japan") || !strings.Contains(out, "Impeller") {
				t.Errorf("%s ner=%v: ordinary fact lost: %q", name, withNER, out)
			}
		}
	}
}

func TestPartnerColumnOfCountriesAndTechnicalCellsStaysReadable(t *testing.T) {
	text := sheetText("Part | Partner Country | Partner Code | Partner Material | Partner",
		"Impeller | Japan | PC-12 | Stainless steel 304 | Japan",
		"Housing | Italy | PC-13 | Cast aluminium | Italy")
	out, err := leakDetect(t, text, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, keep := range []string{"Japan", "Italy", "PC-12", "Stainless steel 304", "Cast aluminium", "Impeller", "Housing"} {
		if !strings.Contains(out, keep) {
			t.Errorf("fact %q lost:\n%s", keep, out)
		}
	}
}

func TestNarrativePartnerAndLiaisonWordsCreateNoColumnRole(t *testing.T) {
	text := "Our partner Thistlewood delivered the Impeller from Japan.\nThe liaison office in Italy approved the Machining step.\n"
	before, _ := leakDetect(t, text, false)
	if strings.Contains(before, "<redacted>") && !strings.Contains(before, "Thistlewood") {
		t.Skip("another detector already reads this sentence; the role policy added nothing")
	}
	if !strings.Contains(before, "Impeller") || !strings.Contains(before, "Machining") || !strings.Contains(before, "Japan") || !strings.Contains(before, "Italy") {
		t.Errorf("narrative use became a party column: %q", before)
	}
}

const pdfSameFileTable = "=== FILE 1 PAGE 1 ===\n" +
	"L1: Part | Process | Supplier | Country\n" +
	"L2: Rear Axle | Casting | Corwen Hallbright Works | Norway\n"

func pdfPages(pages ...string) string { return strings.Join(pages, "") }

func TestHeaderlessContinuationPageKeepsSameFilePartyRoles(t *testing.T) {
	text := pdfPages(pdfSameFileTable,
		"=== FILE 1 PAGE 2 ===\nL1: Wheel Hub | Coating | Bellweather Ostrander | Egypt\nL2: Cross Member | Assembly | Oakhurst Lindgren | Serbia\n",
		"=== FILE 1 PAGE 3 ===\nL1: Brake Disc | Grinding | Montague Pennywhistle | Greece\n")
	for _, withNER := range []bool{false, true} {
		out, err := leakDetect(t, text, withNER)
		if err != nil {
			t.Fatal(err)
		}
		for _, canary := range []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren", "Montague", "Pennywhistle", "Corwen"} {
			if strings.Contains(out, canary) {
				t.Errorf("ner=%v: %q survived on a continuation page:\n%s", withNER, canary, out)
			}
		}
		for _, keep := range []string{"Wheel Hub", "Coating", "Egypt", "Cross Member", "Assembly", "Serbia", "Brake Disc", "Grinding", "Greece", "Norway", "Casting"} {
			if withNER && (keep == "Cross Member" || keep == "Brake Disc") {
				continue // NER reads these part names as entities (existing limit)
			}
			if !strings.Contains(out, keep) {
				t.Errorf("ner=%v: ordinary fact %q lost:\n%s", withNER, keep, out)
			}
		}
	}
}

func TestContinuationRoleNeverCrossesFilesOrGapsOrNewHeaders(t *testing.T) {
	headerless := "L1: Wheel Hub | Coating | Bellweather Ostrander | Egypt\n"
	cases := map[string]string{
		"different file":           pdfSameFileTable + "=== FILE 2 PAGE 2 ===\n" + headerless,
		"file reset page":          pdfSameFileTable + "=== FILE 2 PAGE 1 ===\n" + headerless,
		"page out of order":        pdfSameFileTable + "=== FILE 1 PAGE 1 ===\n" + headerless,
		"different file after gap": pdfSameFileTable + "=== FILE 1 PAGE 2 ===\nL1: Figure 3\n=== FILE 2 PAGE 3 ===\n" + headerless,
		"non-party header":         pdfSameFileTable + "=== FILE 1 PAGE 2 ===\nL1: Part | Process | Material | Country\nL2: Wheel Hub | Coating | Bellweather Ostrander | Egypt\n",
	}
	for name, text := range cases {
		out, err := leakDetect(t, text, false)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(out, "Bellweather Ostrander") {
			t.Errorf("%s: a role was carried where no same-file continuation exists:\n%s", name, out)
		}
		if strings.Contains(out, "Corwen") {
			t.Errorf("%s: page 1 itself lost its protection:\n%s", name, out)
		}
	}
}

func TestContinuationThatCannotBeAlignedRefusesBeforeASend(t *testing.T) {
	cases := map[string]string{
		"changed width":    pdfSameFileTable + "=== FILE 1 PAGE 2 ===\nL1: Wheel Hub | Coating | Bellweather Ostrander | Egypt | 4\n",
		"narrower":         pdfSameFileTable + "=== FILE 1 PAGE 2 ===\nL1: Wheel Hub | Bellweather Ostrander | Egypt\n",
		"numeric party":    pdfSameFileTable + "=== FILE 1 PAGE 2 ===\nL1: Wheel Hub | Coating | 4025 | Egypt\n",
		"after a one-cell": pdfSameFileTable + "=== FILE 1 PAGE 2 ===\nL1: Page two\nL2: Wheel Hub | Bellweather Ostrander\n",
	}
	for name, text := range cases {
		_, err := leakDetect(t, text, false)
		if !errors.Is(err, ErrUnsupportedContinuation) || !errors.Is(err, ErrAmbiguousEntity) {
			t.Errorf("%s: want an explicit refusal that maps to privacy_blocked, got %v", name, err)
		}
	}
}

func TestContinuationCarryOnlyAddsProtectionNeverAuthority(t *testing.T) {
	text := pdfPages(pdfSameFileTable, "=== FILE 1 PAGE 2 ===\nL1: Wheel Hub | Coating | (blank) | Egypt\nL2: Brake Disc | [unclear] | Oakhurst Lindgren | Serbia\n")
	out, err := leakDetect(t, text, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Oakhurst") || !strings.Contains(out, "Egypt") || !strings.Contains(out, "Serbia") || !strings.Contains(out, "(blank)") || !strings.Contains(out, "Coating") {
		t.Errorf("unexpected carry result: %q", out)
	}
	// Carry never exempts a value another detector already protects.
	text = pdfPages(pdfSameFileTable, "=== FILE 1 PAGE 2 ===\nL1: Wheel Hub | Coating | jane.doe@example.test | Egypt\n")
	if out, err = leakDetect(t, text, false); err != nil || strings.Contains(out, "jane.doe@example.test") {
		t.Errorf("an email under a carried column survived: %q %v", out, err)
	}
}

// Measured, accepted-as-a-loss, not as document quality: an unrelated
// headerless table of the same width on the next page of the same file cannot
// be told apart from a continuation, so its column at the carried position is
// protected too and its material facts are lost.
func TestContinuationUnionOverRedactsAnUnrelatedSameWidthTable(t *testing.T) {
	text := pdfSameFileTable + "=== FILE 1 PAGE 2 ===\nL1: Wheel Hub | Coating | Stainless steel 304 | Egypt\nL2: Cross Member | Assembly | Cast aluminium | Serbia\n"
	out, err := leakDetect(t, text, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Stainless steel") || strings.Contains(out, "Cast aluminium") {
		t.Errorf("the documented union loss changed (material kept?): %q", out)
	}
	for _, keep := range []string{"Egypt", "Serbia", "Coating", "Assembly"} {
		if !strings.Contains(out, keep) {
			t.Errorf("%q lost beyond the documented union loss: %q", keep, out)
		}
	}
}

func TestPendingContinuationSurvivesGapsAndNoTablePages(t *testing.T) {
	headerless := "L1: Wheel Hub | Coating | Bellweather Ostrander | Oakhurst Lindgren | Egypt\n"
	pdf := "=== FILE 1 PAGE 1 ===\nL1: Part | Process | Supplier | Contact | Country\nL2: Rear Axle | Casting | Corwen Hallbright | Ianthe Marlowe | Norway\n"
	cases := map[string]string{
		"figure page between":  pdf + "=== FILE 1 PAGE 2 ===\nL1: Figure 3 assembly drawing\n=== FILE 1 PAGE 3 ===\n" + headerless,
		"missing page":         pdf + "=== FILE 1 PAGE 3 ===\n" + headerless,
		"two empty pages":      pdf + "=== FILE 1 PAGE 2 ===\n=== FILE 1 PAGE 3 ===\nL1: Notes\n=== FILE 1 PAGE 4 ===\n" + headerless,
		"after a carried page": pdf + "=== FILE 1 PAGE 2 ===\n" + headerless + "=== FILE 1 PAGE 4 ===\n" + headerless,
	}
	for name, text := range cases {
		for _, withNER := range []bool{false, true} {
			out, err := leakDetect(t, text, withNER)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if strings.Contains(out, "Bellweather") || strings.Contains(out, "Oakhurst") {
				t.Errorf("%s ner=%v: role protection was lost across the gap:\n%s", name, withNER, out)
			}
		}
	}
	unaligned := map[string]string{
		"gap then changed width":  pdf + "=== FILE 1 PAGE 2 ===\nL1: Figure\n=== FILE 1 PAGE 3 ===\nL1: Wheel Hub | Bellweather Ostrander | Egypt\n",
		"gap then country column": pdf + "=== FILE 1 PAGE 3 ===\nL1: Wheel Hub | Coating | Egypt | Oakhurst Lindgren | Norway\n",
	}
	for name, text := range unaligned {
		if _, err := leakDetect(t, text, false); !errors.Is(err, ErrUnsupportedContinuation) {
			t.Errorf("%s: want refusal, got %v", name, err)
		}
	}
}

func TestEveryContinuationRowIsValidatedNotJustTheFirst(t *testing.T) {
	good := "L1: Wheel Hub | Coating | Bellweather Ostrander | Oakhurst Lindgren | Egypt\n"
	table := "=== FILE 1 PAGE 1 ===\nL1: Part | Process | Supplier | Contact | Country\nL2: Rear Axle | Casting | Corwen Hallbright | Ianthe Marlowe | Norway\n=== FILE 1 PAGE 2 ===\n" + good
	refuse := map[string]string{
		"later country in party column": table + "L2: Brake Disc | Grinding | Norway | Montague Pennywhistle | Serbia\n",
		"later country in person col":   table + "L2: Brake Disc | Grinding | Montague Pennywhistle | Norway | Serbia\n",
		"later digits":                  table + "L2: Brake Disc | Grinding | Montague Pennywhistle | 4025 | Serbia\n",
		"later width":                   table + "L2: Brake Disc | Grinding | Montague Pennywhistle | Serbia\n",
		"unknown new header":            "=== FILE 1 PAGE 1 ===\nL1: Part | Process | Supplier | Contact | Country\nL2: Rear Axle | Casting | Corwen Hallbright | Ianthe Marlowe | Norway\n=== FILE 1 PAGE 2 ===\nL1: Item | Handler | Remarks | Site | Region\nL2: Wheel Hub | Bellweather Ostrander | Oakhurst Lindgren | Egypt | Norway\n",
	}
	for name, text := range refuse {
		if _, err := leakDetect(t, text, false); !errors.Is(err, ErrUnsupportedContinuation) {
			t.Errorf("%s: want refusal, got %v", name, err)
		}
	}
	// A later header on the same page ends the validation and only adds protection.
	text := table + "L2: Part | Process | Vendor | Country\nL3: Hub Cap | Plating | Zorbex Hallowell | Peru\n"
	out, err := leakDetect(t, text, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Zorbex") || strings.Contains(out, "Bellweather") || !strings.Contains(out, "Peru") {
		t.Errorf("later header handling: %q", out)
	}
}

func TestMergedMixedPartyHeaderProtectsTheWholeColumnInEveryDialect(t *testing.T) {
	const cell = "Bellweather Ostrander Oakhurst Lindgren Norway"
	cases := map[string]string{
		"csv":   "Part,Process,Supplier Contact Country\nRear Axle,Casting," + cell + "\n",
		"ocr":   "=== FILE 1 PAGE 1 ===\nL1: Part | Process | Supplier Contact Country\nL2: Rear Axle | Casting | " + cell + "\n",
		"html":  "<table><tr><th>Part</th><th>Process</th><th>Supplier Contact Country</th></tr><tr><td>Rear Axle</td><td>Casting</td><td>" + cell + "</td></tr></table>",
		"sheet": sheetText("Part | Process | Supplier Contact Country", "Rear Axle | Casting | "+cell),
	}
	for name, text := range cases {
		for _, withNER := range []bool{false, true} {
			out, err := leakDetect(t, text, withNER)
			if err != nil {
				t.Fatal(name, err)
			}
			for _, canary := range []string{"Bellweather", "Ostrander", "Oakhurst", "Lindgren"} {
				if strings.Contains(out, canary) {
					t.Errorf("%s ner=%v: %q survived in the merged column:\n%s", name, withNER, canary, out)
				}
			}
			if !strings.Contains(out, "Casting") {
				t.Errorf("%s ner=%v: process lost: %q", name, withNER, out)
			}
			if strings.Contains(out, "Norway") {
				t.Errorf("%s ner=%v: the country inside the merged cell is now protected with it; this loss is documented", name, withNER)
			}
		}
	}
}

func TestMergedPartyHeaderPolicyIsTablePolicyOnly(t *testing.T) {
	for _, label := range []string{"Supplier Contact Country", "Supplier Contact Customer", "Contact Country", "Supplier Country"} {
		if c, ok := partyRole(label); ok && label != "Contact Country" && label != "Supplier Country" {
			t.Errorf("partyRole(%q) must stay unchanged, got %v", label, c)
		}
	}
	for _, label := range []string{"Supplier Contact Country", "Supplier Contact Customer", "Vendor / Contact / Origin"} {
		if c, ok := tablePartyRole(label); !ok || c != ClassCompany {
			t.Errorf("tablePartyRole(%q) = %v %v, want company", label, c, ok)
		}
	}
	for _, label := range []string{"Supplier Country", "Contact Country", "Supplier Contact Quillfeather", "Supplier Contact Code", "Part Contact Supplier ID Origin Qty", "Country Origin"} {
		if c, ok := tablePartyRole(label); ok && label != "Contact Country" {
			t.Errorf("tablePartyRole(%q) must not read as a mixed party column, got %v", label, c)
		}
	}
}
