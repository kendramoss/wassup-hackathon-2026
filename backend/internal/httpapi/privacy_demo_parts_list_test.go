package httpapi

import (
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// Live on undelabs.dev (#1209): the parts list built from the pinned PCR
// analyzer example was refused on extract as supplier or contact details,
// though no column names a party.
var pcrPartsHeader = []string{"Product", "Family", "Line", "Part no.", "Type", "Name", "Qty", "Country", "Plant", "Group", "Plant capabilities"}

func pcrPartsRows() [][]string {
	const product = "Fluorescent quantitative PCR detection system FQD-96C"
	parts := []struct{ name, group string }{
		{"Power supply", "pcba_and_sensors"}, {"Support", "hubs_clamps_housings"},
		{"Power supply fixing plate", "hubs_clamps_housings"}, {"Power supply switch", "pcba_and_sensors"},
		{"Main printed circuit board", "pcba_and_sensors"}, {"Monitor", "pcba_and_sensors"},
		{"Wires", "hubs_clamps_housings"}, {"Guide rail assembly", "hubs_clamps_housings"},
		{"Temperature control module", "pcba_and_sensors"}, {"External components", "hubs_clamps_housings"},
	}
	rows := [][]string{pcrPartsHeader}
	for i, p := range parts {
		rows = append(rows, []string{product, "medical_devices", "1", "P-" + string(rune('A'+i)), "Component", p.name, "1", "China", "cn", p.group, "pcba_and_sensors; hubs_clamps_housings"})
	}
	rows = append(rows, []string{product, "medical_devices", "1", "", "Operation", "Final assembly and wiring", "", "Japan", "jp", "final_assembly", "pcba_and_sensors; hubs_clamps_housings; final_assembly"})
	return rows
}

func pcrPartsCSV() []byte {
	var b strings.Builder
	for _, r := range pcrPartsRows() {
		b.WriteString(strings.Join(r, ",") + "\n")
	}
	return []byte(b.String())
}

func pcrPartsXLSX(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	for i, r := range pcrPartsRows() {
		row := make([]any, len(r))
		for j, v := range r {
			row[j] = v
		}
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Sheet1", cell, &row)
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPCRAnalyzerPartsListExtracts(t *testing.T) {
	for _, f := range []upload{{"02-pcr-analyzer.csv", "text/csv", pcrPartsCSV()}, {"02-pcr-analyzer.xlsx", xlsxMIME, pcrPartsXLSX(t)}} {
		t.Run(f.name, func(t *testing.T) {
			hs, _, keys := sourceFilesHarness(t, nil)
			key := issueSourceKey(t, keys, "owner")
			code, up := postSource(t, hs, key, []upload{f})
			if code != 201 {
				t.Fatalf("upload %d %v", code, up)
			}
			id, _ := up["source_id"].(string)
			if c, out := hs.doAs(t, "POST", "/v1/sources/"+id+"/extract", `{}`, map[string]string{"X-API-Key": key}); c != 200 {
				t.Fatalf("extract %d %v", c, out)
			}
		})
	}
}
