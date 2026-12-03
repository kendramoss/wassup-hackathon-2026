package httpapi

import (
	"math"
	"sort"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// #1328: one parts list with the money of both plants. Uploaded alone, it
// fills the group costs at both plants, imports a year and both duty rates.
const oneFileCSV = "Name,Type,Qty,Country,Plant,Group,Plant capabilities,Unit cost (USD),Unit cost at Johor plant (USD),Annual units,Unit price (USD),HTS code,Duty rate China (%),Duty rate Malaysia (%)\n" +
	"Zhongshan plant,plant,,China,Zhongshan plant,,\"final_assembly,motor_fan_assembly,housing_moulding\",,,60000,18.50,8516.31.00,16.4,13.9\n" +
	"Johor plant,plant,,Malaysia,Johor plant,,\"final_assembly,motor_fan_assembly,housing_moulding\",,,,,,,\n" +
	"Motor,component,1,China,Zhongshan plant,motor_fan_assembly,,3.00,2.50,,,,,\n" +
	"Fan,component,2,China,Zhongshan plant,motor_fan_assembly,,0.50,0.40,,,,,\n" +
	"Housing,component,1,China,Zhongshan plant,housing_moulding,,1.00,,,,,,\n" +
	"Final assembly,operation,,China,Zhongshan plant,final_assembly,,,,,,,,\n"

// plantCosts lists a group's costs, smallest first (the plant ids are
// privacy tokens in the response).
func plantCosts(t *testing.T, e map[string]any, group string) []float64 {
	t.Helper()
	gc, _ := e["group_costs"].(map[string]any)
	m, _ := gc[group].(map[string]any)
	var out []float64
	for _, v := range m {
		out = append(out, v.(float64))
	}
	sort.Float64s(out)
	return out
}

func nearAll(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(a[i]-b[i]) > 1e-6 {
			return false
		}
	}
	return true
}

func TestOneFileFillsBothPlantsMoneyOnUpload(t *testing.T) {
	ocr, _ := media.NewOCR(media.Config{TempDir: t.TempDir()})
	hs, raw, keys := sourceFilesHarness(t, ocr)
	key := issueSourceKey(t, keys, "owner")
	d := draftOf(t, hs, key, []upload{{"hair-dryer.csv", "text/csv", []byte(oneFileCSV)}}, map[string]string{"family": "motorised_tools_small_appliances"})
	if len(raw.Calls()) != 0 || d["source"] != "sheet" {
		t.Fatalf("source %v, %d model calls", d["source"], len(raw.Calls()))
	}
	e, _ := d["economics"].(map[string]any)
	if e == nil {
		t.Fatalf("no economics: %v", d["warnings"])
	}
	if e["annual_import_value_usd"] != 1110000.0 {
		t.Errorf("imports a year %v", e["annual_import_value_usd"])
	}
	if dr, _ := e["duty_rates"].(map[string]any); dr["China"] != 0.164 || dr["Malaysia"] != 0.139 {
		t.Errorf("duty rates %v", e["duty_rates"])
	}
	// Motor + 2 fans: Johor (2.50 + 2 x 0.40) x 60000, Zhongshan (3.00 + 2 x 0.50) x 60000.
	if got := plantCosts(t, e, "motor_fan_assembly"); !nearAll(got, []float64{198000, 240000}) {
		t.Errorf("motor_fan_assembly costs %v, want both plants", got)
	}
	if got := plantCosts(t, e, "housing_moulding"); !nearAll(got, []float64{60000}) {
		t.Errorf("housing_moulding costs %v, want Zhongshan only", got)
	}
	src, _ := d["economics_sources"].(map[string]any)
	for _, k := range []string{"group_costs", "duty_rates", "annual_import_value_usd", "hts"} {
		if src[k] != "file" {
			t.Errorf("source of %s = %v", k, src[k])
		}
	}
}

func TestOneFileImportFillsBothPlantsMoney(t *testing.T) {
	hs := newHarness(t, "substantial_transformation")
	body := `{"name":"Hair dryer","family":"motorised_tools_small_appliances","csv":` + jsonString(oneFileCSV) + `}`
	code, out := hs.do(t, "POST", "/v1/products/import", body)
	if code != 200 {
		t.Fatalf("import %d %v", code, out)
	}
	e, _ := out["economics"].(map[string]any)
	if dr, _ := e["duty_rates"].(map[string]any); dr["China"] != 0.164 || dr["Malaysia"] != 0.139 {
		t.Errorf("duty rates %v", e["duty_rates"])
	}
	gc, _ := e["group_costs"].(map[string]any)
	motor, _ := gc["motor_fan_assembly"].(map[string]any)
	if motor["johor_plant"] != 198000.0 || motor["zhongshan_plant"] != 240000.0 {
		t.Errorf("motor_fan_assembly %v", motor)
	}
	if src, _ := out["economics_sources"].(map[string]any); src["duty_rates"] != "file" {
		t.Errorf("sources %v", src)
	}
}
