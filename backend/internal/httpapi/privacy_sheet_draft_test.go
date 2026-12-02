package httpapi

import (
	"os"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/bom"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
)

// #1180: the heat gun sample CSV, uploaded as a source, keeps every part's
// group and each plant's capabilities, as /v1/products/import did. The AI
// reader dropped motor_fan_assembly and switch_cord_minor_parts, so the plan
// search tried no moves.
func TestSheetDraftKeepsTheFilesGroups(t *testing.T) {
	f, err := os.Open("../../../frontend/public/samples/heatgun-bom.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := bom.ReadRows(f)
	if err != nil {
		t.Fatal(err)
	}
	table := extract.TableFact{File: 1, Part: 1, Source: extract.TableSheet, Rows: []extract.RowFact{{Kind: extract.RowColumns, Text: "A | B"}}}
	for i, r := range rows {
		table.Rows = append(table.Rows, extract.RowFact{Row: i + 1, Cells: r})
	}
	templates, err := planner.LoadTemplates()
	if err != nil {
		t.Fatal(err)
	}
	tm, ok := templates["motorised_tools_small_appliances"]
	if !ok {
		t.Fatal("no motorised tools template")
	}
	d, ok := sheetDraft(&extract.SheetFacts{Tables: []extract.TableFact{table}}, "Heat gun", "motorised_tools_small_appliances", &tm)
	if !ok {
		t.Fatal("the sample did not parse as a sheet")
	}
	if d.Source != "sheet" || len(d.Product.Components) != 13 {
		t.Fatalf("source %q, %d components", d.Source, len(d.Product.Components))
	}
	groups := map[string]bool{}
	for _, c := range d.Product.Components {
		if c.Group == "" {
			t.Errorf("%s has no group", c.Name)
		}
		groups[c.Group] = true
	}
	for _, g := range []string{"motor_fan_assembly", "switch_cord_minor_parts", "pcba", "housing_moulding", "heating_element", "cord_knobs_covers"} {
		if !groups[g] {
			t.Errorf("group %s lost", g)
		}
	}
	if len(d.Product.Plants) != 2 {
		t.Fatalf("want 2 plants, got %d", len(d.Product.Plants))
	}
	for _, p := range d.Product.Plants {
		if len(p.Capabilities) < 6 {
			t.Errorf("plant %s keeps only %v", p.Name, p.Capabilities)
		}
	}
}

// A PDF or photo table, or more than one sheet, still goes to the AI reader.
func TestSheetDraftOnlyForOneSheet(t *testing.T) {
	ocr := extract.TableFact{File: 1, Part: 1, Source: extract.TableOCR}
	if _, ok := sheetDraft(&extract.SheetFacts{Tables: []extract.TableFact{ocr}}, "", "", nil); ok {
		t.Fatal("an OCR table was parsed by code")
	}
	if _, ok := sheetDraft(nil, "", "", nil); ok {
		t.Fatal("no sheet facts gave a draft")
	}
}
