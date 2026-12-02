package confidential_test

import (
	"context"
	"encoding/csv"
	"os"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// #1180: every group cell of the heat gun sample survives projection, so the
// sheet's own groups reach the code reader.
func TestHeatGunSampleGroupCellsSurvive(t *testing.T) {
	f, err := os.Open("../../../frontend/public/samples/heatgun-bom.csv")
	if err != nil {
		t.Skip("sample not found:", err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var rows []confidential.DocRow
	for i, rec := range recs {
		rows = append(rows, confidential.DocRow{Row: i + 1, Cells: rec})
	}
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	var out []confidential.DocRow
	_, err = e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.AllowFunctionalIDs("motor_fan_assembly", "pcba", "heating_element", "housing_moulding", "switch_cord_minor_parts", "cord_knobs_covers", "final_assembly")
		var err error
		out, _, err = p.DocRows(rows)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	g := 7 // the Group column
	for i, o := range out {
		if i >= len(recs) || len(recs[i]) <= g || g >= len(o.Cells) {
			continue
		}
		if o.Cells[g] != recs[i][g] {
			t.Errorf("row %d: group %q projected as %q (row %q)", i+1, recs[i][g], o.Cells[g], o.Cells)
		}
	}
}
