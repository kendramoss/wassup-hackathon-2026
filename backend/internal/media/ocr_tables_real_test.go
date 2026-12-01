package media_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// The frozen document-input-v1.1 PDF is read as DATA by the real tesseract and
// pdftoppm. Nothing here reconstructs text from fixture labels or PDF stream
// coordinates: every expectation is a value the engine itself recovered.

func geometryTexts(l []media.TCell, bands int) []string {
	out := make([]string, bands)
	for _, c := range l {
		if c.Band >= 0 && c.Band < bands {
			out[c.Band] = c.Text
		}
	}
	return out
}

func findLine(tp media.TableProv, band int, text string) ([]media.TCell, bool) {
	for _, l := range tp.Lines {
		for _, c := range l {
			if c.Band == band && c.Text == text {
				return l, true
			}
		}
	}
	return nil, false
}

func TestRealOCRRecoversFiveBandsFromFrozenContinuationPDF(t *testing.T) {
	o, _ := realOCR(t)
	pdf, err := os.ReadFile(filepath.Join("../../../eval/privacy/document-input-v1.1/files", "continuation-headerless-readable.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := o.Prepare(context.Background(), []media.Input{input(t, pdf)})
	if err != nil {
		t.Fatal(err)
	}
	// Legacy text keeps merging the three right-hand cells: no behaviour change.
	if !strings.Contains(p.Text, "Rear Axle | Casting | Bellweather Ostrander Oakhurst Lindgren Norway") {
		t.Fatalf("legacy Text changed: %q", p.Text)
	}
	var p1, p2 *media.TableProv
	for i := range p.Tables {
		tp := &p.Tables[i]
		switch {
		case tp.File == 1 && tp.Page == 1:
			p1 = tp
		case tp.File == 1 && tp.Page == 2:
			p2 = tp
		}
	}
	if p1 == nil || p2 == nil {
		t.Fatalf("no table provenance for both pages: %d tables", len(p.Tables))
	}
	if p1.Unanchored || len(p1.Fused) != 0 || len(p1.Bands) != 5 {
		t.Fatalf("page 1 not recovered: unanchored=%v fused=%v bands=%d reason=%v", p1.Unanchored, p1.Fused, len(p1.Bands), p1.Reason)
	}
	for i, b := range p1.Bands {
		if !b.Anchor {
			t.Fatalf("band %d not anchored", i)
		}
	}
	wantHdr := [][]string{{"Part"}, {"Process"}, {"Supplier"}, {"Contact"}, {"Country"}}
	for i, w := range wantHdr {
		if !reflect.DeepEqual(p1.Bands[i].HeaderWords, w) {
			t.Fatalf("band %d header = %v, want %v", i, p1.Bands[i].HeaderWords, w)
		}
	}
	l, ok := findLine(*p1, 0, "Rear Axle")
	if !ok || !reflect.DeepEqual(geometryTexts(l, 5), []string{"Rear Axle", "Casting", "Bellweather Ostrander", "Oakhurst Lindgren", "Norway"}) {
		t.Fatalf("page 1 first data line = %v (found %v)", geometryTexts(l, 5), ok)
	}
	l, ok = findLine(*p1, 0, "Brake Disc")
	if !ok || !reflect.DeepEqual(geometryTexts(l, 5), []string{"Brake Disc", "Machining", "Bellweather Ostrander", "Oakhurst Lindgren", "Greece"}) {
		t.Fatalf("page 1 second data line = %v (found %v)", geometryTexts(l, 5), ok)
	}
	if p2.Unanchored || len(p2.Fused) != 0 || len(p2.Bands) != 5 {
		t.Fatalf("page 2 not anchored by page 1: unanchored=%v fused=%v bands=%d reason=%v", p2.Unanchored, p2.Fused, len(p2.Bands), p2.Reason)
	}
	for i := range p2.Bands {
		if p2.Bands[i].X0 != p1.Bands[i].X0 || p2.Bands[i].X1 != p1.Bands[i].X1 {
			t.Fatalf("page 2 band %d does not reuse page 1 geometry", i)
		}
	}
	for _, c := range []struct{ proc, country string }{{"Coating by Cordelia Featherstone", "Egypt"}, {"Assembly Montague Pennywhistle", "Serbia"}} {
		l, ok := findLine(*p2, 1, c.proc)
		if !ok {
			t.Fatalf("page 2 line with process %q not recovered", c.proc)
		}
		got := geometryTexts(l, 5)
		if got[2] != "Bellweather Ostrander" || got[3] != "Oakhurst Lindgren" || got[4] != c.country {
			t.Fatalf("page 2 right-hand bands = %v", got)
		}
	}
	// Numbers only: measured geometry for the report, never word text.
	t.Logf("measured tol=%d page1 bands=%v page2 bands=%v", p1.Tol, bandRanges(p1.Bands), bandRanges(p2.Bands))
}

func bandRanges(b []media.Band) [][2]int {
	out := make([][2]int, len(b))
	for i := range b {
		out[i] = [2]int{b[i].X0, b[i].X1}
	}
	return out
}
