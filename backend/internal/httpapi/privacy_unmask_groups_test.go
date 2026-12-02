package httpapi

import (
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
)

func TestUnmaskGroupCellsRestoresPartlyMaskedIDs(t *testing.T) {
	tms, err := planner.LoadTemplates()
	if err != nil {
		t.Fatal(err)
	}
	tm := tms["motorised_tools_small_appliances"]
	rows := [][]string{
		{"Name", "Group", "Plant capabilities"},
		{"[PERSON_aaa1]", "motor_[PERSON_l7s7]_assembly", "motor_[PERSON_l7s7]_assembly; pcba; [PERSON_utdw]_cord_minor_parts"},
		{"[PERSON_bbb2]", "[PERSON_utdw]_cord_minor_parts", ""},
		{"[PERSON_ccc3]", "[PERSON_zzzz]", ""},
	}
	got := unmaskGroupCells(rows, &tm)
	if got[1][1] != "motor_fan_assembly" || got[2][1] != "switch_cord_minor_parts" {
		t.Errorf("groups %q, %q", got[1][1], got[2][1])
	}
	if got[1][2] != "motor_fan_assembly; pcba; switch_cord_minor_parts" {
		t.Errorf("capabilities %q", got[1][2])
	}
	if got[1][0] != "[PERSON_aaa1]" || got[3][1] != "[PERSON_zzzz]" {
		t.Errorf("a name or a whole-token cell changed: %q, %q", got[1][0], got[3][1])
	}
	if rows[1][1] != "motor_[PERSON_l7s7]_assembly" {
		t.Error("input rows were changed in place")
	}
}
