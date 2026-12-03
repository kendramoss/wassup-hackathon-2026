package httpapi

import (
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

func TestCurrentSampleFilesDraftWithoutFamilyOrExtractionModels(t *testing.T) {
	for _, bin := range []string{"tesseract", "pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not installed", bin)
		}
	}
	for _, ext := range []string{"csv", "xlsx", "pdf"} {
		t.Run(ext, func(t *testing.T) {
			data, err := os.ReadFile("../../../frontend/public/samples/heatgun-bom." + ext)
			if err != nil {
				t.Fatal(err)
			}
			ocr, err := media.NewOCR(media.Config{TempDir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			hs, raw, keys := sourceFilesHarness(t, ocr)
			key := issueSourceKey(t, keys, "owner")
			mime := map[string]string{"csv": "text/csv", "xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "pdf": "application/pdf"}[ext]
			got := draftOf(t, hs, key, []upload{{"private-supplier." + ext, mime, data}}, nil)
			if len(raw.Calls()) != 0 {
				t.Fatalf("made %d model calls; source %v; facts %v", len(raw.Calls()), got["source"], got["source_facts"])
			}
			if got["source"] != "sheet" && got["source"] != "ocr" {
				t.Fatalf("not deterministic: %v", got["source"])
			}
			if hts := sub(t, got, "product", "hts"); hts != "8419.89.95" {
				t.Errorf("product HTS %v, want 8419.89.95 as the file states (#1321)", hts)
			}
			parts, _ := sub(t, got, "product", "components").([]any)
			ops, _ := sub(t, got, "product", "operations").([]any)
			if len(parts) != 13 || len(ops) != 4 {
				t.Fatalf("got %d parts, %d operations", len(parts), len(ops))
			}
			names := []string{"main housing", "front cover", "heating element", "electric motor", "fan", "motor support", "printed circuit board assembly (PCBA)", "switch", "power cord", "wiring", "knob", "back cover", "support ring, heat insulator and fasteners"}
			uncertain := strings.Contains(strings.ToLower(stringMustJSON(got["warnings"])), "could not be read")
			for i, row := range parts {
				part := row.(map[string]any)
				country := "China"
				if i < 3 {
					country = "Thailand"
				}
				if domain.NormalizeCountry(part["made_in"].(string)) != domain.NormalizeCountry(country) {
					t.Errorf("part %d country %v, want %s", i+1, part["made_in"], country)
				}
				allowedUnclear := map[int]string{1: "cover", 4: "HG-3002", 12: "ring, heat insulator and fasteners"}
				if part["name"] != names[i] && (ext != "pdf" || !uncertain || allowedUnclear[i] != part["name"]) {
					t.Errorf("part %d name %v, want literal %s or explicit OCR warning", i+1, part["name"], names[i])
				}
			}
			for i, row := range ops {
				op := row.(map[string]any)
				if ext != "pdf" && op["group"] != "final_assembly" {
					t.Errorf("operation %d group %v", i+1, op["group"])
				}
				if op["plant"] == nil || op["plant"] == "" {
					t.Errorf("operation %d lost plant", i+1)
				}
				if strings.TrimSpace(op["name"].(string)) == "" {
					t.Errorf("operation %d lost name", i+1)
				}
			}
			if ext != "pdf" && !strings.Contains(stringMustJSON(got["sheet_facts"]), `"qty":"4"`) {
				t.Error("stated wiring quantity lost")
			}
			t.Logf("%s: 13 parts / 4 operations, zero model calls, OCR uncertainty=%v", ext, uncertain)
		})
	}
}

func TestOCRTableDraftDoesNotInventMissingProductName(t *testing.T) {
	sf := &extract.SheetFacts{Tables: []extract.TableFact{{Source: extract.TableOCR, Rows: []extract.RowFact{
		{Cells: []string{"Name", "Country", "Type"}},
		{Cells: []string{"Motor", "China", "component"}},
		{Cells: []string{"Assembly", "Thailand", "operation"}},
	}}}}
	d, ok := ocrDraft(sf, "", "", nil)
	if !ok {
		t.Fatal("readable unnamed table fell back to model")
	}
	if d.Product.Name != "" {
		t.Fatalf("invented product name %q", d.Product.Name)
	}
}
