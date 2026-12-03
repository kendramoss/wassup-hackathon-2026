package bom

import (
	"strings"
	"testing"
)

// #1328: one parts list carries the money of both plants.
const twoPlantCSV = `Name,Type,Qty,Country,Plant,Group,Unit cost (USD),Unit cost at Johor plant (USD),Annual units,Unit price (USD),Duty rate China (%),Duty rate Malaysia (%)
Zhongshan plant,plant,,China,Zhongshan plant,,,,60000,18.50,16.4,13.9%
Johor plant,plant,,Malaysia,Johor plant,,,,,,,
Motor,component,1,China,Zhongshan plant,motor_fan_assembly,3.00,2.50,,,,
Fan,component,2,China,Zhongshan plant,motor_fan_assembly,0.50,0.40,,,,
Housing,component,1,China,Zhongshan plant,housing_moulding,1.00,,,,,
Final assembly,operation,,China,Zhongshan plant,final_assembly,2.00,1.60,,,,
`

func TestParseMoneyReadsEveryPlantsCostAndDutyRates(t *testing.T) {
	m, w := ParseMoney(readCSV(t, twoPlantCSV), Options{})
	if len(w) != 0 {
		t.Fatalf("warnings %v", w)
	}
	want := map[string]map[string]float64{
		"motor_fan_assembly": {"zhongshan_plant": (3 + 2*0.5) * 60000, "johor_plant": (2.5 + 2*0.4) * 60000},
		"housing_moulding":   {"zhongshan_plant": 60000},
		"final_assembly":     {"zhongshan_plant": 120000, "johor_plant": 96000},
	}
	for g, plants := range want {
		for pl, v := range plants {
			if got := m.GroupCosts[g][pl]; got < v-1e-6 || got > v+1e-6 {
				t.Errorf("%s at %s = %v, want %v (all %v)", g, pl, got, v, m.GroupCosts)
			}
		}
		if len(m.GroupCosts[g]) != len(plants) {
			t.Errorf("%s plants %v, want %v", g, m.GroupCosts[g], plants)
		}
	}
	if m.DutyRates["China"] != 0.164 || m.DutyRates["Malaysia"] != 0.139 || len(m.DutyRates) != 2 {
		t.Errorf("duty rates %v", m.DutyRates)
	}
	if m.AnnualImportValueUSD != 1110000 {
		t.Errorf("annual import value %v", m.AnnualImportValueUSD)
	}
	// Only part rows go to the source import's join; the operation is in GroupCosts.
	if len(m.OtherPlant) != 2 || m.OtherPlant[0] != (OtherPlantCost{Name: "Motor", Plant: "johor_plant", PerUnit: 2.5}) || m.OtherPlant[1].PerUnit != 0.8 {
		t.Errorf("other plant rows %+v", m.OtherPlant)
	}
}

func TestPlantCostColumnForTheRowsOwnPlantIsNotCountedTwice(t *testing.T) {
	csv := "Name,Country,Plant,Group,Unit cost (USD),Unit cost at Zhongshan plant (USD),Unit cost at Johor plant (USD),Annual units\n" +
		"Johor plant,Malaysia,Johor plant,,,,,\n" +
		"Motor,China,Zhongshan plant,motor_fan_assembly,3,3,2.5,1000\n" +
		"Fan,China,Zhongshan plant,motor_fan_assembly,,1,0.5,\n"
	m, w := ParseMoney(readCSV(t, csv), Options{})
	if len(w) != 0 {
		t.Fatalf("warnings %v", w)
	}
	// Motor: own 3 (the Zhongshan column repeats it); Fan has no own Unit cost, so its Zhongshan column counts.
	if got := m.GroupCosts["motor_fan_assembly"]; got["zhongshan_plant"] != 4000 || got["johor_plant"] != 3000 {
		t.Errorf("group costs %v", got)
	}
}

func TestExtraColumnsSayHowToFixAColumn(t *testing.T) {
	rows := readCSV(t, "Name,Country,Plant,Unit cost at Johor plant,Unit cost at Johor plant (EUR),Unit cost at Penang (USD),Duty rate Atlantis (%),Duty rate (%)\nMotor,China,Ningbo,1,1,1,5,5\nJohor plant,Malaysia,Johor plant,,,,,\n")
	plants, duties, w := ExtraColumns(rows[0], NewPlantIDs(rows))
	if len(plants) != 0 || len(duties) != 0 {
		t.Errorf("used columns %v %v", plants, duties)
	}
	joined := strings.Join(w, "\n")
	for _, s := range []string{`name the column "Unit cost at Johor plant (USD)"`, "Penang is not a plant in this parts list", `"Atlantis" is not a country`} {
		if !strings.Contains(joined, s) {
			t.Errorf("warnings miss %q:\n%s", s, joined)
		}
	}
}

func TestBadDutyRateCellIsIgnoredWithAWarning(t *testing.T) {
	m, w := ParseMoney(readCSV(t, "Name,Country,Duty rate China (%)\nMotor,China,120\nFan,China,16.4\n"), Options{})
	if len(w) != 1 || !strings.Contains(w[0], "not a percent from 0 to 100") || m.DutyRates["China"] != 0.164 {
		t.Errorf("rates %v warnings %v", m.DutyRates, w)
	}
}

func TestPlantCostColumnIsNotTheUnitCostColumn(t *testing.T) {
	rows := readCSV(t, "Name,Country,Qty,Unit cost at Johor plant (USD),Annual units\nMotor,China,1,2.5,1000\nJohor plant,Malaysia,,,\n")
	f := ReadFacts(rows, []int{1, 2, 3})
	if _, ok := f.Labels["unit_cost"]; ok || f.Parts[0].UnitCost != "" {
		t.Errorf("the Johor column was read as the row's own unit cost: %v %+v", f.Labels, f.Parts[0])
	}
}
