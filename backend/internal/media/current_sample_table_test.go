package media

import (
	"context"
	"os"
	"os/exec"
	"testing"
)

func TestCurrentSamplePDFKeepsPrintedTableColumns(t *testing.T) {
	for _, bin := range []string{"tesseract", "pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not installed", bin)
		}
	}
	data, err := os.ReadFile("../../../frontend/public/samples/heatgun-bom.pdf")
	if err != nil {
		t.Fatal(err)
	}
	info, err := Check(data)
	if err != nil {
		t.Fatal(err)
	}
	ocr, err := NewOCR(Config{TempDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	p, err := ocr.Prepare(context.Background(), []Input{{Info: info, Data: data}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Tables) != 2 {
		t.Fatalf("got %d tables, want 2 pages", len(p.Tables))
	}
	for _, table := range p.Tables {
		if table.Unanchored || len(table.Bands) != 9 {
			t.Fatalf("printed table columns fused: %s", table.String())
		}
	}
	if got := p.Tables[0].Bands[4].HeaderWords; len(got) != 1 || got[0] != "Qty" {
		t.Fatalf("quantity header not distinct: %q", got)
	}
	if got := p.Tables[0].Bands[5].HeaderWords; len(got) != 1 || got[0] != "Country" {
		t.Fatalf("country header not distinct: %q", got)
	}
}
