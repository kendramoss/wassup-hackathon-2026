package bom

import (
	"math"
	"os"
	"strings"
	"testing"
)

// #1328: one file holds the parts and the money. The merged hair dryer file
// gives both plants' group costs, the import value and both duty rates; the
// numbers match the old hair-dryer-money.csv to within $2 a year.
func TestParseMoneyOneFileBothPlants(t *testing.T) {
	raw, err := os.ReadFile("testdata/hair-dryer-one-file.csv")
	if err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, string(raw))
	p, _, err := Parse(rows, Options{Name: "Hair dryer"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Components) != 6 || len(p.Plants) != 2 {
		t.Fatalf("parts list changed by the money columns: %d parts, %d plants", len(p.Components), len(p.Plants))
	}
	m, warnings := ParseMoney(rows, Options{})
	if len(warnings) != 0 {
		t.Errorf("warnings: %v", warnings)
	}
	if m.AnnualImportValueUSD != 1110000 {
		t.Errorf("import value = %v, want 1110000", m.AnnualImportValueUSD)
	}
	if m.DutyRates["China"] != 0.164 || m.DutyRates["Malaysia"] != 0.139 || len(m.DutyRates) != 2 {
		t.Errorf("duty rates = %v", m.DutyRates)
	}
	ids := NewPlantIDs(rows)
	zs, jh := ids.ID("Zhongshan plant", "China"), ids.ID("Johor plant", "Malaysia")
	// The yearly cost of each group at both plants, as hair-dryer-money.csv states it.
	want := map[string][2]float64{
		"motor_fan_assembly":      {192000, 199700},
		"pcba":                    {108000, 111200},
		"heating_element":         {62700, 66000},
		"housing_moulding":        {51300, 54000},
		"switch_cord_minor_parts": {36000, 37800},
		"cord_knobs_covers":       {42000, 44100},
		"final_assembly":          {80600, 84000},
	}
	if len(m.GroupCosts) != len(want) {
		t.Errorf("groups = %v", m.GroupCosts)
	}
	for g, w := range want {
		got := m.GroupCosts[g]
		if len(got) != 2 || math.Abs(got[zs]-w[0]) > 2 || math.Abs(got[jh]-w[1]) > 2 {
			t.Errorf("%s = %v, want Zhongshan %v and Johor %v", g, got, w[0], w[1])
		}
	}
}

// A file with only the old columns reads as before: one plant per part.
func TestParseMoneyOwnPlantOnly(t *testing.T) {
	rows := readCSV(t, "name,country,plant,group,unit cost,annual units\nmotor,China,Zhongshan plant,motor_fan_assembly,2,10\n")
	m, w := ParseMoney(rows, Options{})
	if len(w) != 0 || len(m.GroupCosts["motor_fan_assembly"]) != 1 || m.DutyRates != nil {
		t.Errorf("money = %+v, warnings %v", m, w)
	}
}

// A plant column naming no plant in the file is reported, not invented; a
// bad duty rate is reported and skipped; a plant column may drop "plant".
func TestParseMoneyPlantColumnChecks(t *testing.T) {
	rows := readCSV(t, "name,country,plant,group,unit cost,unit cost at Johor (USD),unit cost at Penang plant (USD),duty rate China (%),annual units\n"+
		"motor,China,Zhongshan plant,motor_fan_assembly,2,3,4,150,10\n"+
		"shell,Malaysia,Johor plant,housing_moulding,1,,,,\n")
	m, w := ParseMoney(rows, Options{})
	jh := NewPlantIDs(rows).ID("Johor plant", "Malaysia")
	if m.GroupCosts["motor_fan_assembly"][jh] != 30 {
		t.Errorf("Johor cost = %v, want 30", m.GroupCosts["motor_fan_assembly"])
	}
	if len(m.GroupCosts["motor_fan_assembly"]) != 2 {
		t.Errorf("an unknown plant got a cost: %v", m.GroupCosts["motor_fan_assembly"])
	}
	if m.DutyRates != nil || len(w) != 2 {
		t.Errorf("duty %v, warnings %v; want no rate and 2 warnings", m.DutyRates, w)
	}
}

// ReadFacts keeps the row's own unit cost column, lists the other plants',
// and reads the operation row for its cost.
func TestReadFactsCostAt(t *testing.T) {
	raw, err := os.ReadFile("testdata/hair-dryer-one-file.csv")
	if err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, string(raw))
	nums := make([]int, len(rows))
	for i := range nums {
		nums[i] = i + 1
	}
	f := ReadFacts(rows, nums)
	if f.Labels["unit_cost"] != "Unit cost (USD)" {
		t.Errorf("unit cost label = %q", f.Labels["unit_cost"])
	}
	if len(f.Parts) == 0 || f.Parts[0].UnitCost != "3.20" || len(f.Parts[0].CostAt) != 2 || f.Parts[0].CostAt[1] != (PlantCost{Country: "Malaysia", UnitCost: "3.3283"}) {
		t.Errorf("first part = %+v", f.Parts[0])
	}
	if last := f.Parts[len(f.Parts)-1]; !last.Operation || last.UnitCost != "1.40" {
		t.Errorf("operation row = %+v", last)
	}
}

// A country column names that country's one plant; with two plants there it
// is reported and its costs are left out.
func TestParseMoneyCountryColumnNeedsOnePlant(t *testing.T) {
	rows := readCSV(t, `name,country,plant,group,unit cost,unit cost in China (USD),annual units
motor,Malaysia,Johor plant,motor_fan_assembly,2,3,10
shell,China,Zhongshan plant,housing_moulding,1,,
cord,China,Ningbo plant,cord_knobs_covers,1,,
`)
	m, w := ParseMoney(rows, Options{})
	if len(m.GroupCosts["motor_fan_assembly"]) != 1 || len(w) != 1 || !strings.Contains(w[0], "more than one plant") {
		t.Errorf("costs %v, warnings %v", m.GroupCosts, w)
	}
}
