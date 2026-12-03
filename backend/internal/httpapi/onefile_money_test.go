package httpapi

import (
	"math"
	"os"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// #1328: the merged hair dryer file, uploaded alone the way the business
// check does, fills the money for both plants: every group's yearly cost at
// Zhongshan and Johor, 1,110,000 a year and both duty rates, all from the file.
func TestOneFileUploadFillsBothPlantsMoney(t *testing.T) {
	raw, err := os.ReadFile("../bom/testdata/hair-dryer-one-file.csv")
	if err != nil {
		t.Fatal(err)
	}
	keys := apikey.New(apikey.NewMemory())
	model := llm.FakeText(preserveAnswer)
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(model, "one-file")
		d.MediaExtractor = extract.New(guarded, "test")
		d.Extractor = extract.New(guarded, "test")
		d.Family = &fakeFamily{}
	})
	key := issueSourceKey(t, keys, "owner")
	draft := draftOf(t, hs, key, []upload{{"hair-dryer.csv", "text/csv", raw}}, nil)
	if draft["source"] != "sheet" {
		t.Fatalf("not read as a sheet: %v", draft["source"])
	}
	if v := sub(t, draft, "economics", "annual_import_value_usd"); v != float64(1110000) {
		t.Errorf("import value = %v", v)
	}
	duty, _ := sub(t, draft, "economics", "duty_rates").(map[string]any)
	if duty["China"] != 0.164 || duty["Malaysia"] != 0.139 {
		t.Errorf("duty rates = %v", duty)
	}
	// With privacy on, plant names are masked; each country has one plant.
	plants := map[string]string{}
	ps, _ := sub(t, draft, "product", "plants").([]any)
	for _, p := range ps {
		m := p.(map[string]any)
		plants[m["country"].(string)] = m["id"].(string)
	}
	zs, jh := plants["China"], plants["Malaysia"]
	if zs == "" || jh == "" {
		t.Fatalf("plants = %v", plants)
	}
	costs, _ := sub(t, draft, "economics", "group_costs").(map[string]any)
	want := map[string][2]float64{
		"motor_fan_assembly": {192000, 199700}, "pcba": {108000, 111200}, "heating_element": {62700, 66000},
		"housing_moulding": {51300, 54000}, "switch_cord_minor_parts": {36000, 37800}, "cord_knobs_covers": {42000, 44100},
		"final_assembly": {80600, 84000},
	}
	for g, w := range want {
		got, _ := costs[g].(map[string]any)
		z, _ := got[zs].(float64)
		j, _ := got[jh].(float64)
		if math.Abs(z-w[0]) > 2 || math.Abs(j-w[1]) > 2 {
			t.Errorf("%s = %v, want Zhongshan %v and Johor %v", g, got, w[0], w[1])
		}
	}
	src, _ := draft["economics_sources"].(map[string]any)
	if src["duty_rates"] != "file" || src["annual_import_value_usd"] != "file" {
		t.Errorf("sources = %v", src)
	}
}
