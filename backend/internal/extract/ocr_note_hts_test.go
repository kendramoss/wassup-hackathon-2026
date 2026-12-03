package extract_test

import (
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
)

func noteTable(source string, notes ...string) extract.TableFact {
	t := extract.TableFact{File: 1, Part: 1, Source: source}
	for i, n := range notes {
		t.Rows = append(t.Rows, extract.RowFact{Row: i + 1, Kind: extract.RowText, Text: n})
	}
	t.Rows = append(t.Rows,
		extract.RowFact{Row: 9, Cells: []string{"Name", "HTS code"}},
		extract.RowFact{Row: 10, Cells: []string{"Motor", "8501.10.40"}},
		extract.RowFact{Row: 11, Kind: extract.RowText, Text: "HTS code 9999.99.99"})
	return t
}

func TestOCRNoteHTS(t *testing.T) {
	cases := []struct {
		name  string
		notes []string
		src   string
		want  string
	}{
		{"label block over values (#1321 sample)", []string{"Assembled in; Plants Family; HTS code", "Thailand; Rayong plant (TH) small appliances; 8419.89.95"}, extract.TableOCR, "8419.89.95"},
		{"same line", []string{"HTS code: 8419.89.95"}, extract.TableOCR, "8419.89.95"},
		{"ten digits no dots", []string{"HTSUS 8419899500"}, extract.TableOCR, "8419899500"},
		{"no label", []string{"Rev. C", "8419.89.95"}, extract.TableOCR, ""},
		{"unclear code", []string{"HTS code", "[unclear]"}, extract.TableOCR, ""},
		{"two codes", []string{"HTS code", "8419.89.95; 8516.79.00"}, extract.TableOCR, ""},
		{"six digits", []string{"HTS code: 8419.89"}, extract.TableOCR, ""},
		{"not two lines down", []string{"HTS code", "Thailand", "8419.89.95"}, extract.TableOCR, ""},
		{"sheet tables are read as sheets", []string{"HTS code: 8419.89.95"}, extract.TableSheet, ""},
		{"table and footer lines ignored", nil, extract.TableOCR, ""},
	}
	for _, c := range cases {
		if got := extract.OCRNoteHTS([]extract.TableFact{noteTable(c.src, c.notes...)}); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	a := noteTable(extract.TableOCR, "HTS code: 8419.89.95")
	b := noteTable(extract.TableOCR, "HTS code: 8516.79.00")
	b.File = 2
	if got := extract.OCRNoteHTS([]extract.TableFact{a, b}); got != "" {
		t.Errorf("two files with different codes: got %q", got)
	}
}
