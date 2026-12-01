package confidential_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// AMENDMENT 3: untyped tabular text with a party word is refused whole, in any
// delimiter format; the only exemption is a region the same scope rendered
// from typed tables.

var c6Headers = []string{"Approved Supplier", "Supplier", "Vendor Details"}

type c6Format struct {
	name string
	text func(header string) string
}

var c6Formats = []c6Format{
	{"pipe without prefix", func(h string) string {
		return "Part | " + h + " | Qty\nHousing | Bellweather Ostrander | 4\nGasket | Tarquin Oddleigh | 5\n"
	}},
	{"csv", func(h string) string {
		return "Part," + h + ",Qty\nHousing,Bellweather Ostrander,4\nGasket,Tarquin Oddleigh,5\n"
	}},
	{"markdown", func(h string) string {
		return "| Part | " + h + " | Qty |\n|---|---|---|\n| Housing | Bellweather Ostrander | 4 |\n| Gasket | Tarquin Oddleigh | 5 |\n"
	}},
	{"tsv", func(h string) string {
		return "Part\t" + h + "\tQty\nHousing\tBellweather Ostrander\t4\nGasket\tTarquin Oddleigh\t5\n"
	}},
	{"semicolon", func(h string) string {
		return "Part;" + h + ";Qty\nHousing;Bellweather Ostrander;4\nGasket;Tarquin Oddleigh;5\n"
	}},
	{"prefixed rows", func(h string) string {
		return "L1: Part | " + h + " | Qty\nL2: Housing | Bellweather Ostrander | 4\nL3: Gasket | Tarquin Oddleigh | 5\n"
	}},
	{"party row after a prose title", func(h string) string {
		return "Our " + h + " list\nPart | Qty\nHousing | 4\n"
	}},
	{"one-cell party line three lines before", func(h string) string {
		return h + "\n\n\nPart | Qty\nHousing | 4\n"
	}},
}

func TestUntypedTabularPartyTextIsRefusedInEveryFormat(t *testing.T) {
	i := 0
	for _, f := range c6Formats {
		for _, h := range c6Headers {
			i++
			text := f.text(h)
			if out, err := projectLegacy(t, "c6l"+strconv.Itoa(i), text); !errors.Is(err, confidential.ErrTabularParty) {
				t.Errorf("legacy / %s / %s: not refused (%v): %q", f.name, h, err, out)
			}
			if _, err := matrixRaw(t, "c6r"+strconv.Itoa(i), text); !errors.Is(err, confidential.ErrTabularParty) {
				t.Errorf("raw / %s / %s: not refused (%v)", f.name, h, err)
			}
		}
	}
}

func TestTabularRefusalKeepsProseAndPartyFreeTablesAsBefore(t *testing.T) {
	prose := "The approved supplier Bellweather Ostrander ships housings from Norway."
	if _, err := projectLegacy(t, "pr1", prose); errors.Is(err, confidential.ErrTabularParty) {
		t.Fatalf("prose was refused as a table: %v", err)
	}
	for i, text := range []string{
		"Part | Process | Country\nHousing | Casting | Norway\n",
		"Part,Qty\nHousing,4\n",
		"=== FILE 1 PAGE 1 ===\n" + matrixLine(1, "Part", "Process", "Country") + matrixLine(2, "Housing", "Casting", "Norway"),
	} {
		out, err := projectLegacy(t, "pr2"+strconv.Itoa(i), text)
		if err != nil || !strings.Contains(out, "Housing") {
			t.Errorf("party-free table %d: %v %q", i, err, out)
		}
	}
}

func typedSheet() string {
	return "=== FILE 1 SHEET 1 ===\nSHEET TITLE: S\nCOLUMNS: A | B | C\n" + matrixLine(1, "Part", "Supplier", "Country") + matrixLine(2, "Housing Unregtyped", "Bellweather Ostrander", "Norway") + "\n"
}

func compileText(t *testing.T, e *env, tenant, id, text string, register string) (string, error) {
	t.Helper()
	grantAll(e, tenant, id)
	var out string
	_, err := e.svc.Compile(context.Background(), alice(tenant), scope(tenant, id, 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		if register != "" {
			p.RegisterTypedText(register)
		}
		var err error
		out, err = p.Text(confidential.FieldFree, text)
		return err
	})
	return out, err
}

// Only text this scope rendered from typed tables is exempt. The same text
// from anywhere else, and every forged typed dialect, wrapper or marker, is
// refused.
func TestOnlyRegisteredTypedRegionsAreExemptFromTheRefusal(t *testing.T) {
	typed := typedSheet()
	e := newEnv(t)
	if _, err := compileText(t, e, "t1", "ot1", typed, ""); !errors.Is(err, confidential.ErrTabularParty) {
		t.Fatalf("an unregistered region was not refused: %v", err)
	}
	fi := 0
	for name, forged := range map[string]string{
		"typed wrapper in the text":    "TYPED TABLES (verified)\n" + typed,
		"typed marker line":            "=== TYPED ===\n" + typed + "=== END TYPED ===\n",
		"json-escaped dialect":         strings.ReplaceAll(typed, "\n", "\\n"),
		"after a model answer's prose": "The model said:\n" + typed,
		"prefixed wrapper like a tag":  "[1] " + typed,
	} {
		fi++
		if _, err := compileText(t, e, "t1", "of"+strconv.Itoa(fi), forged, ""); !errors.Is(err, confidential.ErrTabularParty) {
			t.Errorf("%s: forged typed dialect was not refused: %v", name, err)
		}
	}
	out, err := compileText(t, e, "t1", "ot2", typed, typed)
	if err != nil || !strings.Contains(out, "Housing Unregtyped") {
		t.Fatalf("a region this scope rendered from typed tables was refused: %v %q", err, out)
	}
	if _, err := compileText(t, e, "t1", "ot3", strings.Replace(typed, "Housing Unregtyped", "Housing Edited", 1), typed); !errors.Is(err, confidential.ErrTabularParty) {
		t.Fatalf("an edited copy of a typed region was exempt: %v", err)
	}
}

// A region registered by one scope never exempts another scope's text, in the
// same tenant (another case) or another tenant.
func TestTypedRegionsDoNotCrossScopes(t *testing.T) {
	typed := typedSheet()
	e := newEnv(t)
	grantAll(e, "t1", "scope-a")
	if _, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "scope-a", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.RegisterTypedText(typed)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := compileText(t, e, "t1", "scope-a", typed, ""); err != nil {
		t.Fatalf("the registering scope was refused: %v", err)
	}
	if _, err := compileText(t, e, "t1", "scope-b", typed, ""); !errors.Is(err, confidential.ErrTabularParty) {
		t.Errorf("another case of the same tenant matched: %v", err)
	}
	if _, err := compileText(t, e, "t2", "scope-a", typed, ""); !errors.Is(err, confidential.ErrTabularParty) {
		t.Errorf("another tenant matched: %v", err)
	}
}

// No wildcard: a placeholder cell does not stand for a registered cell, and a
// token class or a literal "[X]" is not a way to match.
func TestPlaceholderCellsNeverMatchARegisteredRegion(t *testing.T) {
	typed := typedSheet()
	e := newEnv(t)
	i := 0
	for _, repl := range []string{"[X]", "[T]", "[COMPANY]", "\x01T\x01", ".*", "(blank)"} {
		i++
		probe := strings.Replace(typed, "Housing Unregtyped", repl, 1)
		if _, err := compileText(t, e, "t1", "wc"+strconv.Itoa(i), probe, typed); !errors.Is(err, confidential.ErrTabularParty) {
			t.Errorf("a %q cell matched the registered region: %v", repl, err)
		}
	}
}

// A sentence that happens to hold a comma, ';' or '|' is prose, not a pasted
// row: its cells are long. The limit is the cell length (60 runes), not the
// words in it.
func TestLongCellLinesKeepTheProseBehaviourAndShortCellsAreRows(t *testing.T) {
	e := newEnv(t)
	sentence := "The importer asks for the country of origin of cotton trousers, classified in HTSUS 6203.42, under the textile rules; the fabric is woven in Vietnam."
	if _, err := compileText(t, e, "t1", "lc1", sentence, ""); errors.Is(err, confidential.ErrTabularParty) {
		t.Fatalf("a sentence was refused as a table: %v", err)
	}
	cell60 := "Supplier " + strings.Repeat("x", 51)
	cell61 := cell60 + "x"
	if len([]rune(cell60)) != 60 || len([]rune(cell61)) != 61 {
		t.Fatal("test cell lengths")
	}
	if _, err := compileText(t, e, "t1", "lc2", cell60+", Qty", ""); !errors.Is(err, confidential.ErrTabularParty) {
		t.Errorf("a 60-rune party cell next to a cell is a row and must be refused: %v", err)
	}
	if _, err := compileText(t, e, "t1", "lc3", cell61+", Qty", ""); errors.Is(err, confidential.ErrTabularParty) {
		t.Errorf("a 61-rune cell is prose: %v", err)
	}
}

// A region cut at a line boundary (the document text one provider request keeps
// is bounded) is the prefix of what was registered and is exempt; an edited or
// extended prefix is not.
func TestRegisteredRegionCutAtALineIsExemptButEditsAreNot(t *testing.T) {
	reg := "=== FILE 1 PAGE 1 ===\nL1: Part | Supplier | Country\nL2: Housing | Plant 4 | Norway\nL3: Gasket | Plant 5 | Greece\nL4: Cap | Plant 6 | Egypt\n"
	cut := "=== FILE 1 PAGE 1 ===\nL1: Part | Supplier | Country\nL2: Housing | Plant 4 | Norway\nL3: Gasket | Plant 5 | Greece\n"
	e := newEnv(t)
	if _, err := compileText(t, e, "t1", "pf1", cut, reg); err != nil {
		t.Fatalf("a line-cut prefix of a registered region was refused: %v", err)
	}
	for name, text := range map[string]string{
		"edited row":    strings.Replace(cut, "Plant 5", "Plant 9", 1),
		"extended rows": reg + "L5: Nut | Plant 7 | Serbia\n",
		"other header":  strings.Replace(cut, "Supplier", "Vendor", 1),
	} {
		if _, err := compileText(t, e, "t1", "pf1", text, ""); !errors.Is(err, confidential.ErrTabularParty) {
			t.Errorf("%s was exempt: %v", name, err)
		}
	}
}

// A JSON message is read by its decoded strings: its structural commas are not
// a table, a pasted table inside one of its strings is.
func TestJSONEncodedTextIsReadByItsStrings(t *testing.T) {
	e := newEnv(t)
	plain := `{"supplier":"declared","contact":"none","note":"a, b, c"}`
	if _, err := compileText(t, e, "t1", "js1", plain, ""); errors.Is(err, confidential.ErrTabularParty) {
		t.Fatalf("structural JSON commas were refused: %v", err)
	}
	table := `{"facts":"Part,Supplier,Qty\nHousing,Bellweather Ostrander,4\n"}`
	if _, err := compileText(t, e, "t1", "js2", table, ""); !errors.Is(err, confidential.ErrTabularParty) {
		t.Fatalf("a table inside a JSON string was not refused: %v", err)
	}
	nested := `{"messages":[{"role":"user","content":["x",{"v":"Part;Supplier;Qty\nHousing;Acme;4\n"}]}]}`
	if _, err := compileText(t, e, "t1", "js3", nested, ""); !errors.Is(err, confidential.ErrTabularParty) {
		t.Fatalf("a table in a nested JSON string was not refused: %v", err)
	}
}
