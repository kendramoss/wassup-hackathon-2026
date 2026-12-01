package httpapi

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// fallbackCase reads one frozen v1 cohort file with its labels and the
// fragments and layout notes the overlays add, as the offline report does.
func fallbackCase(t *testing.T, id string) (cohortFile, cohortLabel) {
	t.Helper()
	var cf cohortFile
	for _, g := range cohortFiles(t) {
		if g.id == id {
			cf = g
		}
	}
	if cf.id == "" {
		t.Fatalf("no cohort file %s", id)
	}
	man := cohortManifest{}
	mb, err := os.ReadFile(filepath.Join(cohortDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(mb, &man); err != nil {
		t.Fatal(err)
	}
	for _, e := range man.Entries {
		if e.ID == id {
			if cf.data, err = os.ReadFile(filepath.Join(cohortDir, e.File)); err != nil {
				t.Fatal(err)
			}
		}
	}
	lb := loadCohortLabels(t, cohortDir)[id]
	var ov cohortOverlay
	ob, err := os.ReadFile(filepath.Join(cohortDir11, "v1-overlay.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(ob, &ov); err != nil {
		t.Fatal(err)
	}
	lb.PrivateFragments = ov.Cases[id].PrivateFragments
	var f2 cohortFix2Overlay
	fb, err := os.ReadFile(filepath.Join(cohortDir11, "fix2-overlay.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(fb, &f2); err != nil {
		t.Fatal(err)
	}
	o := f2.Cases[id]
	lb.Family, lb.CSVDataRecords, lb.ContractGaps, lb.HeaderCells, lb.Cost, lb.LayoutNote = o.Family, o.CSVDataRecords, o.ContractGaps, o.HeaderCells, o.Cost, o.LayoutNote
	return cf, lb
}

func leaksOf(r cohortResult) []string {
	var out []string
	for _, o := range r.Observations {
		if o.Kind == "leak" {
			out = append(out, o.Channel+": "+o.Key)
		}
	}
	return out
}

// The CSV whose quoted cells span lines and whose party columns have unknown
// labels is read as a typed table, predicted and reloaded, with every party
// name tokenized and the countries and processes kept. The family questions
// of a pump case carry a comma-split line naming a maker or supplier; it is
// our own text, and it must not refuse the case.
func TestMultiLineCSVReachesPredictionWithNoPartyNameSent(t *testing.T) {
	cf, lb := fallbackCase(t, "csv-unknown-columns-multiline")
	r := runCohortCase(t, "document-input-v1", cf, lb, nil, "in-process", "")
	for _, k := range []string{"upload_201", "http_extract_200", "http_predict_201", "http_predict_provider_request", "mcp_extract_ok", "mcp_predict_ok", "saved_case_reloaded"} {
		if !r.Coverage[k] {
			t.Errorf("stage %s did not succeed: %+v", k, r.Stages)
		}
	}
	if l := leaksOf(r); len(l) > 0 {
		t.Errorf("private values reached a channel: %v", l)
	}
}

// A PDF whose second page repeats the header but prints a cell across a
// column (a name running from the process column into the party column) is
// read as a typed table. The run that crosses the boundary is one party value
// and is tokenized whole, so the row's process is lost with the name; the rest
// of the page stays typed. It reaches prediction and no party name, first name
// or surname fragment is sent anywhere.
func TestOverprintedRepeatedHeaderPDFReachesPredictionWithNoPartyNameSent(t *testing.T) {
	for _, bin := range []string{"tesseract", "pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("native OCR tool %s missing", bin)
		}
	}
	ocr, err := media.NewOCR(media.Config{TempDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	var prep extract.Preparer = ocr
	cf, lb := fallbackCase(t, "pdf-continuation-repeated-header")
	r := runCohortCase(t, "document-input-v1", cf, lb, prep, "native", "")
	for _, k := range []string{"upload_201", "http_extract_200", "http_predict_201", "http_predict_provider_request", "mcp_extract_ok", "mcp_predict_ok", "saved_case_reloaded"} {
		if !r.Coverage[k] {
			t.Errorf("stage %s did not succeed: %+v", k, r.Stages)
		}
	}
	if l := leaksOf(r); len(l) > 0 {
		t.Errorf("private values reached a channel: %v", l)
	}
}
