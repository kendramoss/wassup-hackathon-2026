package confidential_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

func docProject(t *testing.T, rows []confidential.DocRow) ([]confidential.DocRow, []string) {
	t.Helper()
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	var out []confidential.DocRow
	var reasons []string
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.AllowFunctionalIDs("primary_metal_forming")
		var err error
		out, reasons, err = p.DocRows(rows)
		return err
	})
	if err != nil {
		t.Fatalf("DocRows: %v", err)
	}
	return out, reasons
}

func row(n int, cells ...string) confidential.DocRow {
	return confidential.DocRow{Row: n, Cells: cells}
}

func cellsOf(rows []confidential.DocRow, i int) []string { return rows[i].Cells }

func TestDocRowsPartyColumnsTokenizeAndTypedCellsKeep(t *testing.T) {
	out, _ := docProject(t, []confidential.DocRow{
		row(1, "Part", "Process", "Supplier", "Contact", "Country"),
		row(2, "Rear Axle", "Casting", "Bellweather Ostrander", "Oakhurst Lindgren", "Norway"),
	})
	got := cellsOf(out, 1)
	if strings.Contains(strings.Join(got, "|"), "Bellweather") || strings.Contains(strings.Join(got, "|"), "Lindgren") {
		t.Fatalf("party cells leaked: %v", got)
	}
	if !strings.HasPrefix(got[2], "[COMPANY_") || !strings.HasPrefix(got[3], "[PERSON_") {
		t.Fatalf("party cells not tokenized by their classes: %v", got)
	}
	if got[1] != "Casting" || got[4] != "Norway" {
		t.Fatalf("process and country must survive: %v", got)
	}
}

func TestDocRowsCountryRoleNeverHidesAPerson(t *testing.T) {
	out, _ := docProject(t, []confidential.DocRow{
		row(1, "Material", "Country"),
		row(2, "Steel", "Norway"),
		row(3, "Steel", "Tarquin Oddleigh at tarquin.oddleigh@relay.example.org"),
	})
	if strings.Contains(strings.Join(out[2].Cells, "|"), "tarquin.oddleigh") || strings.Contains(strings.Join(out[2].Cells, "|"), "Oddleigh") {
		t.Fatalf("a person under Country survived: %v", out[2].Cells)
	}
	if out[1].Cells[1] != "Norway" {
		t.Fatalf("valid country lost: %v", out[1].Cells)
	}
}

func TestDocRowsProcessWithEmbeddedPersonIsNotPreservedWholesale(t *testing.T) {
	out, _ := docProject(t, []confidential.DocRow{
		row(1, "Part", "Process"),
		row(2, "Wheel Hub", "Coating by Cordelia Featherstone"),
	})
	got := out[1].Cells[1]
	if strings.Contains(got, "Cordelia") || strings.Contains(got, "Featherstone") {
		t.Fatalf("embedded person survived in a process cell: %q", got)
	}
	if !strings.HasPrefix(got, "Coating") {
		t.Fatalf("the process word should stay readable: %q", got)
	}
}

func TestDocRowsRegisteredGroupKeptUnregisteredGoesToDetector(t *testing.T) {
	out, _ := docProject(t, []confidential.DocRow{
		row(1, "Process", "Country"),
		row(2, "primary_metal_forming", "Norway"),
		row(3, "my_private_group", "Norway"),
	})
	if out[1].Cells[0] != "primary_metal_forming" {
		t.Fatalf("registered group lost: %v", out[1].Cells)
	}
}

func TestDocRowsStickyPartyColumnSurvivesBlankRowUnknownHeaderAndNewTable(t *testing.T) {
	out, _ := docProject(t, []confidential.DocRow{
		row(1, "Part", "Supplier", "Country"),
		row(2, "Housing", "Bellweather Ostrander", "Vietnam"),
		row(3, "", "", ""),
		row(4, "Lead time", "Ref", "Where"),
		row(5, "Gearbox", "Oakhurst Lindgren", "China"),
	})
	for _, i := range []int{1, 4} {
		if strings.Contains(strings.Join(out[i].Cells, "|"), "Ostrander") || strings.Contains(strings.Join(out[i].Cells, "|"), "Lindgren") {
			t.Fatalf("row %d: party column lost its protection: %v", i, out[i].Cells)
		}
	}
}

func TestDocRowsCanonicalHeaderAfterABlankRowRelabelsAPartyColumn(t *testing.T) {
	out, _ := docProject(t, []confidential.DocRow{
		row(1, "Part", "Supplier", "Country"),
		row(2, "Housing", "Bellweather Ostrander", "Vietnam"),
		row(4, "Material", "Process", "Country"),
		row(5, "Steel", "Casting", "Norway"),
	})
	if strings.Contains(strings.Join(out[1].Cells, "|"), "Ostrander") {
		t.Fatalf("table 1 supplier leaked: %v", out[1].Cells)
	}
	if out[2].Kind != confidential.DocBreak {
		t.Fatalf("the new table must be marked so the text path starts it under its own wrapper: %+v", out)
	}
	if out[4].Cells[1] != "Casting" || out[4].Cells[2] != "Norway" {
		t.Fatalf("table 2 process/country were poisoned by table 1: %v", out[4].Cells)
	}
}

// A label row with no blank row before it proves nothing: a private value can
// equal a label word, so the party column stays protected.
func TestDocRowsLabelRowWithoutABlankRowDoesNotReleaseAPartyColumn(t *testing.T) {
	out, _ := docProject(t, []confidential.DocRow{
		row(1, "Part", "Supplier", "Country"),
		row(2, "Housing", "Bellweather Ostrander", "Vietnam"),
		row(3, "Origin", "Group", "Qty"),
		row(4, "Cord", "Quillfeatherbrook", "4"),
	})
	for _, r := range out {
		if r.Kind == confidential.DocBreak {
			t.Fatalf("a table boundary was invented without a blank row: %+v", out)
		}
	}
	if strings.Contains(strings.Join(out[3].Cells, "|"), "Quillfeatherbrook") || strings.Contains(strings.Join(out[2].Cells, "|"), "Group") {
		t.Fatalf("the party column was released by a label row: %v %v", out[2].Cells, out[3].Cells)
	}
}

func TestDocRowsAmbiguousMergedPartyHeadersProtectAndReport(t *testing.T) {
	for _, h := range []string{"Supplier & Contact Country", "Supplier / Contact (Country)", "Supplier, Contact: Country of Origin", "Supplier Contact Country", "Contact Person Country"} {
		out, reasons := docProject(t, []confidential.DocRow{
			row(1, "Part", h),
			row(2, "Housing", "Bellweather Ostrander"),
			row(3, "Gearbox", "Norway"),
		})
		if strings.Contains(out[1].Cells[1], "Ostrander") {
			t.Errorf("%q: merged party cell leaked: %v", h, out[1].Cells)
		}
		if out[2].Cells[1] != "Norway" {
			t.Errorf("%q: a valid country in a protected column should stay: %v", h, out[2].Cells)
		}
		found := false
		for _, r := range reasons {
			found = found || r == "ambiguous_party_region"
		}
		if !found {
			t.Errorf("%q: the ambiguity must be reported, got %v", h, reasons)
		}
	}
}

func TestDocRowsKnownPrivateInventoryWinsOverTypedPreservation(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	var out []confidential.DocRow
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.Inventory().Add(confidential.ClassCompany, "Casting")
		var err error
		out, _, err = p.DocRows([]confidential.DocRow{row(1, "Part", "Process"), row(2, "Hub", "Casting Works")})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out[1].Cells[1], "Casting") {
		t.Fatalf("a private inventory match must win: %v", out[1].Cells)
	}
}

func TestDocRowsForgedStructureIsRefused(t *testing.T) {
	e := newEnv(t)
	for name, rows := range map[string][]confidential.DocRow{
		"kind":    {{Kind: "evil", Text: "x"}},
		"columns": {{Kind: confidential.DocColumns, Text: "A | not a column"}},
		"merge":   {{Kind: confidential.DocMerge, Text: "A1:ZZZZ9"}},
	} {
		grantAll(e, "t1", "c-"+name)
		_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c-"+name, 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
			_, _, err := p.DocRows(rows)
			return err
		})
		if err == nil {
			t.Errorf("%s: forged structure was accepted", name)
		}
	}
}

func TestDocRowsTokenInNewContextIsRefusedNotTrusted(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		_, _, err := p.DocRows([]confidential.DocRow{row(1, "Part", "Supplier"), row(2, "Hub", "[COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa]")})
		return err
	})
	if err == nil {
		t.Fatal("a token this context did not mint must be refused")
	}
}

func TestDocRowsTextRowsAndTitlesGoThroughTheDetector(t *testing.T) {
	out, _ := docProject(t, []confidential.DocRow{
		{Kind: confidential.DocTitle, Text: "Costs for Quillmoor Industries Ltd. contact tarquin.oddleigh@relay.example.org"},
		{Row: 3, Kind: confidential.DocText, Text: "Origin Vietnam; ask tarquin.oddleigh@relay.example.org"},
	})
	for _, r := range out {
		if strings.Contains(r.Text, "tarquin.oddleigh") {
			t.Fatalf("title/text row leaked an email: %q", r.Text)
		}
	}
	if !strings.Contains(out[1].Text, "Vietnam") {
		t.Fatalf("country in a text row lost: %q", out[1].Text)
	}
}

var _ = context.Background

// Every header form that must be protected or refused, on both the raw
// fallback side (DocRows) and the legacy text side (Projector.Text).
var partyHeaderVariants = []string{
	"Supplier & Contact Country", "Contact Person Country", "Supplier&Contact Country", "Supplier + Contact Country",
	"Supplier, Contact & Country", "Supplier (Contact) Country", "SUPPLIER   &  CONTACT  COUNTRY", "Supplier & Contact Country *",
	"Supplier & Contact Country Code", "Supplier Address", "Vendor Details", "Manufacturer Info", "Vendor (Tier 1)",
	"\uff33\uff55\uff50\uff50\uff4c\uff49\uff45\uff52 & \uff23\uff4f\uff4e\uff54\uff41\uff43\uff54 \uff23\uff4f\uff55\uff4e\uff54\uff52\uff59",
	"\uff36\uff45\uff4e\uff44\uff4f\uff52 Details",
	"Supp\u200blier & Contact Country", "Supplier\u00a0Address", "Vendor\u2060 Details", "Supp\u00adlier Details",
	"Suppliers Details", "Subsupplier Details", "Sub-Supplier Details", "Tier 2 Suppliers", "Vendors", "Supplier_Details",
	"Suppli\u00e9r Details", "Suppli\u0301er Details", "Sup plier Details", "S u p p l i e r Details", "Vend or Details",
	"Su\u0440\u0440lier Details", "Suppl\u0456er Details", "\u0405upplier Details", "Vendo\u0433 Details", "\u03bdendor Details",
	"Suppl\u0131er Details", "\u054fupplier Details", "S\u057dpplier Details", "Ven\u03b4or Details",
	"Su\u03c1\u03c1lier Details", "\u03a3upplier Details", "Manufactur\u0435r Info", "Custom\u0435r Details", "Compan\u0443 Info",
}

func TestDocRowsRawLegacyTextWithAnUnreadablePartyHeaderIsRefused(t *testing.T) {
	e := newEnv(t)
	headers := partyHeaderVariants
	for i, h := range headers {
		for j, layout := range []string{
			"=== FILE 1 PAGE 1 ===\nL1: Part | %s | Qty\nL2: Housing | Bellweather Ostrander | 4\n",
			"L1: Part | %s | Qty\nL2: Housing | Bellweather Ostrander | 4\n",
			"=== FILE 1 PAGE 1 ===\nL1: %s | Part | Qty\nL2: Bellweather Ostrander | Housing | 4\n",
		} {
			id := "r" + strconv.Itoa(i) + "x" + strconv.Itoa(j)
			grantAll(e, "t1", id)
			var out []confidential.DocRow
			text := fmt.Sprintf(layout, h)
			_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", id, 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
				var err error
				out, _, err = p.DocRows([]confidential.DocRow{{Kind: confidential.DocRaw, Text: text}})
				return err
			})
			if err == nil && len(out) > 0 {
				leftOutOrRefused(t, fmt.Sprintf("header %q layout %d", h, j), err, out[0].Text)
			}
		}
	}
}

func TestDocRowsRawLegacyTextWithAHeaderTheLegacyRulesReadIsRefusedAsATaintedRegion(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	var out []confidential.DocRow
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		var err error
		out, _, err = p.DocRows([]confidential.DocRow{{Kind: confidential.DocRaw, Text: "=== FILE 1 PAGE 1 ===\nL1: Part | Supplier | Country\nL2: Housing | Bellweather Ostrander | Norway\n"}})
		return err
	})
	if err == nil && len(out) > 0 {
		leftOutOrRefused(t, "tainted region", err, out[0].Text)
		if !strings.Contains(out[0].Text, "Housing") || !strings.Contains(out[0].Text, "Norway") || strings.Contains(out[0].Text, "Supplier") {
			t.Fatalf("the supplier column was not left out cleanly: %q", out[0].Text)
		}
	}
}

func projectLegacy(t *testing.T, id, text string) (string, error) {
	t.Helper()
	e := newEnv(t)
	grantAll(e, "t1", id)
	var out string
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", id, 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.AllowFunctionalIDs("casting", "machining", "stamping", "welding")
		var err error
		out, err = p.Text(confidential.FieldFree, text)
		return err
	})
	return out, err
}

// The legacy projector reads OCR text for the routes that do not use typed
// tables (extract-media, extract, a JSON facts source). A party word in any
// header form protects its column, read on the folded form, exactly as in the
// typed path.
func TestLegacyOCRTextWithAPartyWordHeaderProtectsItsColumnOnTheFoldedForm(t *testing.T) {
	for i, h := range partyHeaderVariants {
		text := fmt.Sprintf("=== FILE 1 PAGE 1 ===\nL1: Part | %s | Qty\nL2: Housing | Bellweather Ostrander | 4\n", h)
		out, err := projectLegacy(t, "l"+strconv.Itoa(i), text)
		if err == nil && (strings.Contains(out, "Bellweather") || strings.Contains(out, "Ostrander")) {
			t.Errorf("header %q: the party name was sent: %q", h, out)
		}
		if err != nil {
			t.Logf("header %q refused: %v", h, err)
		}
	}
}

func TestLegacyOCRTextWithProtectedOrPlainHeadersStaysAvailable(t *testing.T) {
	out, err := projectLegacy(t, "ok1", "=== FILE 1 PAGE 1 ===\nL1: Part | Supplier | Country\nL2: Housing | Bellweather Ostrander | Norway\n")
	if err != nil || out != "=== FILE 1 PAGE 1 ===\nL1: Part | Country\nL2: Housing | Norway\n" {
		t.Fatalf("untyped table text with a party header must keep the rest without the party column: %v %q", err, out)
	}
	out, err = projectLegacy(t, "ok2", "=== FILE 1 PAGE 1 ===\nL1: Part | Process | Country\nL2: Housing | Casting | Norway\n")
	if err != nil || !strings.Contains(out, "Casting") || !strings.Contains(out, "Norway") {
		t.Fatalf("%v %q", err, out)
	}
}

// A data cell in a protected supplier column is tokenized whole, even when it
// holds a party word; the header-role detection only ever adds protection.
func TestLegacyOCRPartyWordInsideADataCellOfAProtectedColumnIsStillTokenized(t *testing.T) {
	for i, v := range []string{"Ostrander Customer Services", "Quillfeather Supplier Holdings", "Tarquin Oddleigh Company", "Wren Oddleigh Owner", "Bellweather Vendor Group"} {
		text := fmt.Sprintf("=== FILE 1 PAGE 1 ===\nL1: Part | Supplier | Qty\nL2: Housing | %s | 4\n", v)
		out, err := projectLegacy(t, "d"+strconv.Itoa(i), text)
		if err != nil {
			continue
		}
		for _, w := range strings.Fields(v) {
			if w == "Customer" || w == "Services" || w == "Supplier" || w == "Holdings" || w == "Company" || w == "Owner" || w == "Vendor" || w == "Group" {
				continue
			}
			if strings.Contains(out, w) {
				t.Errorf("value %q: %q was sent: %q", v, w, out)
			}
		}
		if strings.Contains(out, "| 4") && !strings.Contains(out, "Supplier") {
			continue // the supplier column was left out whole
		}
		if !strings.Contains(out, "[COMPANY_") && !strings.Contains(out, "[PERSON_") {
			t.Errorf("value %q was not tokenized: %q", v, out)
		}
		if strings.Contains(out, "Supplier Holdings") || strings.Contains(out, "Customer Services") {
			t.Errorf("value %q left words in the clear: %q", v, out)
		}
	}
}

const dataCellWordsText = "=== FILE 1 PAGE 1 ===\nL1: Part | Process | Supplier | Country\n" +
	"L2: Contact Spring | Casting | Bellweather Ostrander | Norway\n" +
	"L3: Owner's Manual Holder | Machining | Oakhurst Lindgren | Egypt\n" +
	"L4: Designer Hook | Stamping | Cordelia Featherstone | Serbia\n" +
	"L5: Authority Plating | Welding | Montague Pennywhistle | Greece\n"

// A data cell with a party word ("Contact Spring") taints its table region
// (AMENDMENT 2): legacy text keeps countries and registered processes and
// tokenizes the part and supplier cells; the raw fallback refuses the region.
func TestDataCellsWithPartyWordsDoNotProtectTheirColumnLegacyText(t *testing.T) {
	out, err := projectLegacy(t, "dc1", dataCellWordsText)
	if !errors.Is(err, confidential.ErrTabularParty) || out != "" {
		t.Fatalf("untyped table text with a party word must be refused (AMENDMENT 3): %v %q", err, out)
	}
}

func TestDataCellsWithPartyWordsDoNotProtectTheirColumnRawFallback(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "dc2")
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "dc2", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		_, _, err := p.DocRows([]confidential.DocRow{{Kind: confidential.DocRaw, Text: dataCellWordsText}})
		return err
	})
	if err == nil {
		t.Fatal("raw fallback accepted a tainted region")
	}
}

func spanRow(n int, span []int, cells ...string) confidential.DocRow {
	return confidential.DocRow{Row: n, Cells: cells, Span: span}
}

// A cell that runs from the Process column into the Supplier column touches a
// party column: the whole cell, including the words left of the boundary, is
// one party value and is tokenized whole. The Country column is untouched.
func TestDocRowsAWideCellTouchingAPartyColumnIsTokenizedWhole(t *testing.T) {
	out, reasons := docProject(t, []confidential.DocRow{
		row(1, "Part", "Process", "Supplier", "Contact", "Country"),
		spanRow(2, []int{0, 1, 0, 0, 0}, "Bracket Arm", "Painting by Ludovic HartwelKestrel Holdings", "", "Ainsworth Pryce", "Peru"),
	})
	got := strings.Join(out[1].Cells, "|")
	for _, w := range []string{"Painting", "Ludovic", "Hartwel", "Kestrel", "Holdings", "Ainsworth", "Pryce"} {
		if strings.Contains(got, w) {
			t.Fatalf("%q survived: %v", w, out[1].Cells)
		}
	}
	if !strings.HasPrefix(out[1].Cells[1], "[COMPANY_") || out[1].Cells[2] != "" || out[1].Cells[4] != "Peru" || out[1].Cells[0] != "Bracket Arm" {
		t.Fatalf("cells: %v", out[1].Cells)
	}
	found := false
	for _, r := range reasons {
		found = found || r == "ambiguous_party_region"
	}
	if !found {
		t.Fatalf("a wide cell must be reported: %v", reasons)
	}
}

// Forged geometry: a party name printed into the Country column is never kept
// as a country, wherever the cell starts.
func TestDocRowsAPartyNameExtendingIntoACountryColumnIsNotKeptAsACountry(t *testing.T) {
	out, _ := docProject(t, []confidential.DocRow{
		row(1, "Part", "Supplier", "Country"),
		spanRow(2, []int{0, 1, 0}, "Hub", "Kestrelmoor Holdings Peru", ""),
		spanRow(3, []int{0, 0, 0}, "Cap", "Kestrelmoor Holdings", "Chile"),
	})
	if strings.Contains(strings.Join(out[1].Cells, "|"), "Kestrelmoor") || strings.Contains(strings.Join(out[1].Cells, "|"), "Peru") {
		t.Fatalf("the name or its country survived: %v", out[1].Cells)
	}
	if !strings.HasPrefix(out[1].Cells[1], "[COMPANY_") {
		t.Fatalf("cells: %v", out[1].Cells)
	}
	if out[2].Cells[2] != "Chile" {
		t.Fatalf("an ordinary country cell must survive: %v", out[2].Cells)
	}
}

// A wide cell is always tokenized whole, also between columns that are not
// party columns: the detector can miss an invented name, so neither the name
// nor the process or country words of the cell are kept, and the cell is
// reported. Ordinary rows keep their typed cells.
func TestDocRowsAWideCellBetweenNonPartyColumnsIsTokenizedWhole(t *testing.T) {
	out, reasons := docProject(t, []confidential.DocRow{
		row(1, "Part", "Process", "Country"),
		spanRow(2, []int{0, 1, 0}, "Hub", "Coating by Bellweather Ostrander Norway", ""),
		spanRow(3, []int{0, 1, 0}, "Hub", "Casting Norway", ""),
		spanRow(4, []int{0, 0, 0}, "Cap", "Casting", "Norway"),
	})
	for _, i := range []int{1, 2} {
		got := strings.Join(out[i].Cells, "|")
		for _, w := range []string{"Bellweather", "Ostrander", "Coating", "Casting", "Norway"} {
			if strings.Contains(got, w) {
				t.Fatalf("%q survived in a wide cell: %v", w, out[i].Cells)
			}
		}
		if !strings.HasPrefix(out[i].Cells[1], "[COMPANY_") || out[i].Cells[2] != "" || out[i].Cells[0] != "Hub" {
			t.Fatalf("wide cell: %v", out[i].Cells)
		}
	}
	if out[3].Cells[1] != "Casting" || out[3].Cells[2] != "Norway" {
		t.Fatalf("ordinary row must keep typed cells: %v", out[3].Cells)
	}
	found := false
	for _, r := range reasons {
		found = found || r == "ambiguous_party_region"
	}
	if !found {
		t.Fatalf("a wide cell must be reported: %v", reasons)
	}
}

// A row that carries a span is never read as a header row.
func TestDocRowsARowWithASpanIsNeverAHeader(t *testing.T) {
	out, _ := docProject(t, []confidential.DocRow{
		row(1, "Part", "Supplier", "Country"),
		spanRow(2, []int{0, 1, 0}, "Part", "Supplier Country", ""),
		row(3, "Hub", "Kestrelmoor Holdings", "Peru"),
	})
	if out[2].Cells[1] == "Kestrelmoor Holdings" || strings.Contains(strings.Join(out[2].Cells, "|"), "Kestrelmoor") {
		t.Fatalf("party survived after a spanning row: %v", out[2].Cells)
	}
}
