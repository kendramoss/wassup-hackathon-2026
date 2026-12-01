package httpapi

import (
	"path/filepath"
	"testing"
)

func TestPrivacyExecutionDevelopmentPlanUsesFrozenPayloadAndSelfExclusion(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := studyExecutionPlan(root, "dev", "utility")
	if err != nil {
		t.Fatal("frozen DEV plan could not be constructed")
	}
	if len(jobs) != 540 {
		t.Fatal("DEV denominator changed")
	}
	seen := map[string]bool{}
	for _, job := range jobs {
		id := job.CaseID + "/" + job.Mode + "/" + string(rune('0'+job.Repeat))
		if seen[id] || job.Case.ID != job.CaseID || job.Case.Facts == "" || job.Case.Date.IsZero() || len(job.Case.Exclude) != 1 || job.Case.Exclude[0] == job.CaseID {
			t.Fatal("invalid or duplicated source-bound DEV job")
		}
		seen[id] = true
	}
}
func TestPrivacyExecutionSupplementMetadataEqualsExistingFrozenIDs(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	ids, hash, err := studyExecutionContract(root)
	if err != nil || len(hash) != 64 {
		t.Fatal("execution metadata refused")
	}
	rows, err := readStudySupplemental()
	if err != nil || len(rows) != len(ids) {
		t.Fatal("supplemental count mismatch")
	}
	for i, row := range rows {
		if ids[i] != row.ID {
			t.Fatal("supplemental tail IDs drifted from unchanged fixtures")
		}
	}
}
