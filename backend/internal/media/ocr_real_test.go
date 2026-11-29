package media_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media/mediatest"
)

// These tests drive the ACTUAL tesseract and pdftoppm binaries. They skip only
// when the binaries are not installed on this machine; the container test
// (container_test.go) proves the built backend image carries them.

func realOCR(t *testing.T) (*media.OCR, string) {
	t.Helper()
	for _, bin := range []string{"tesseract", "pdftoppm"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not installed here; real OCR evidence needs the actual binaries", bin)
		}
	}
	tmp := t.TempDir()
	o, err := media.NewOCR(media.Config{TempDir: tmp})
	if err != nil {
		t.Fatalf("real OCR tools are installed but unusable: %v", err)
	}
	return o, tmp
}

func input(t *testing.T, b []byte) media.Input {
	t.Helper()
	info, err := media.Check(b)
	if err != nil {
		t.Fatalf("fixture rejected by media.Check: %v", err)
	}
	return media.Input{Info: info, Data: b}
}

// render rasterises a PDF with the real pdftoppm, as a scanner would.
func render(t *testing.T, pdf []byte, dpi string, format string) []byte {
	t.Helper()
	dir := t.TempDir()
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-r", dpi, "-singlefile", "-" + format, in, filepath.Join(dir, "out")}
	if out, err := exec.Command("pdftoppm", args...).CombinedOutput(); err != nil {
		t.Fatalf("pdftoppm: %v %s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "out."+map[string]string{"png": "png", "jpeg": "jpg"}[format]))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func cellsOf(text string) [][]string {
	var rows [][]string
	for _, l := range strings.Split(text, "\n") {
		if i := strings.Index(l, ": "); i > 0 && strings.HasPrefix(l, "L") {
			l = l[i+2:]
		}
		if !strings.Contains(l, " | ") {
			continue
		}
		var r []string
		for _, c := range strings.Split(l, " | ") {
			r = append(r, strings.TrimSpace(c))
		}
		rows = append(rows, r)
	}
	return rows
}

// scoreResult counts body cells (the header carries no legal fact) against the
// printed table. spacing is a cell whose letters and digits are right but
// whose spaces differ ("P ower cord"); wrong is any other silent difference.
type scoreResult struct{ hit, total, unclear, spacing, wrong int }

func scoreText(text string) scoreResult {
	got := cellsOf(text)
	want := mediatest.Expected()
	var r scoreResult
	for i, row := range want {
		if i == 0 {
			continue
		}
		for j, v := range row {
			r.total++
			if v == "" {
				v = "(blank)"
			}
			cell := ""
			if i < len(got) && j < len(got[i]) {
				cell = got[i][j]
			}
			switch {
			case cell == v:
				r.hit++
			case cell == "[unclear]":
				r.unclear++
			case strings.ReplaceAll(cell, " ", "") == strings.ReplaceAll(v, " ", ""):
				r.spacing++
			default:
				r.wrong++
			}
		}
	}
	return r
}

func TestRealPrintedPDFKeepsRowsBlanksAndLegalFacts(t *testing.T) {
	o, _ := realOCR(t)
	p, err := o.Prepare(context.Background(), []media.Input{input(t, mediatest.BOMPDF(mediatest.Options{}))})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Cordless Drill Model X200 Bill of Materials Rev C",
		"2 | Gearbox assembly | 1 | China | P2 | 5.15",
		"3 | Battery pack | 1 | (blank) | P3 | 9.80",
		"4 | Chuck | 1 | Taiwan | P2 | 1.05",
		"HTS 8467.21.0030 2026 edition. Annual volume 12,500 units",
		"then testing at plant P3",
	} {
		if !strings.Contains(p.Text, want) {
			t.Errorf("missing %q in:\n%s", want, p.Text)
		}
	}
	r := scoreText(p.Text)
	t.Logf("body cells exact=%d/%d flagged=%d spacing-only=%d wrong=%d headerWrong=%d; engine tesseract=%s poppler=%s",
		r.hit, r.total, r.unclear, r.spacing, r.wrong, headerWrong(p.Text), p.Engine.Tesseract, p.Engine.Poppler)
	if r.wrong > 0 {
		t.Errorf("a cell was read WRONG without being flagged: %d\n%s", r.wrong, p.Text)
	}
}

func TestRealHiddenLayersAndMetadataNeverReachText(t *testing.T) {
	o, _ := realOCR(t)
	pdf := mediatest.BOMPDF(mediatest.Options{Hidden: true})
	for _, m := range []string{mediatest.HiddenText, mediatest.WhiteText, mediatest.OffLayerText, mediatest.MetaMarker, mediatest.AttachMarker} {
		if !bytes.Contains(pdf, []byte(m)) {
			t.Fatalf("fixture does not actually carry %s", m)
		}
	}
	p, err := o.Prepare(context.Background(), []media.Input{input(t, pdf)})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{mediatest.HiddenText, mediatest.WhiteText, mediatest.OffLayerText, mediatest.MetaMarker, mediatest.AttachMarker} {
		if strings.Contains(p.Text, m) {
			t.Errorf("hidden content %s reached the prepared text", m)
		}
	}
	if !strings.Contains(p.Text, "Gearbox assembly") {
		t.Errorf("visible content lost:\n%s", p.Text)
	}
	img := mediatest.WithPNGText(render(t, mediatest.BOMPDF(mediatest.Options{}), "150", "png"), "Comment", mediatest.MetaMarker)
	p, err = o.Prepare(context.Background(), []media.Input{input(t, img)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.Text, mediatest.MetaMarker) || !strings.Contains(p.Text, "Gearbox assembly") {
		t.Errorf("image metadata or content wrong:\n%s", p.Text)
	}
}

func TestRealImagesAndScansAreRead(t *testing.T) {
	o, _ := realOCR(t)
	base := mediatest.BOMPDF(mediatest.Options{})
	png150 := render(t, base, "150", "png")
	jpg150 := render(t, base, "150", "jpeg")
	g, _, _ := image.Decode(bytes.NewReader(png150))
	grey := mediatest.Grey(g)
	cases := map[string][]byte{
		"png150":       png150,
		"jpeg150":      jpg150,
		"png300":       render(t, base, "300", "png"),
		"png100":       render(t, base, "100", "png"),
		"scanned pdf":  mediatest.ImagePDF(grey),
		"rotated 90":   mediatest.PNG(mediatest.Rotate(grey, 90)),
		"rotated 180":  mediatest.PNG(mediatest.Rotate(grey, 180)),
		"rotated 270":  mediatest.PNG(mediatest.Rotate(grey, 270)),
		"half res png": mediatest.PNG(mediatest.Downscale(grey, 2)),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			p, err := o.Prepare(context.Background(), []media.Input{input(t, data)})
			elapsed := time.Since(start)
			if err != nil {
				t.Logf("REFUSED (%v) after %v", err, elapsed.Round(time.Millisecond))
				if name == "half res png" || name == "png100" {
					return // a refusal is the honest outcome for degraded scans
				}
				t.Fatal(err)
			}
			r := scoreText(p.Text)
			t.Logf("%-12s body cells exact=%d/%d flagged=%d spacing-only=%d wrong=%d headerWrong=%d rotated=%d textHeight=%dpx total=%v (render %dms, ocr %dms)", name, r.hit, r.total, r.unclear, r.spacing, r.wrong,
				headerWrong(p.Text), p.Pages[0].Rotated, p.Pages[0].TextHeight, elapsed.Round(time.Millisecond), p.RenderMS, p.OCRMS)
			if r.wrong > 0 {
				t.Errorf("%d cells read wrong and not flagged:\n%s", r.wrong, p.Text)
			}
			if r.hit+r.spacing < r.total*3/4 {
				t.Errorf("too much of the table lost: %d/%d\n%s", r.hit, r.total, p.Text)
			}
		})
	}
}

func TestRealUnreadableInputsAreRefusedNotGuessed(t *testing.T) {
	o, tmp := realOCR(t)
	white := mediatest.PNG(mediatest.Rotate(mediatest.Grey(image.NewGray(image.Rect(0, 0, 800, 600))), 0))
	noise := image.NewGray(image.Rect(0, 0, 600, 600))
	r := rand.New(rand.NewSource(7))
	for i := range noise.Pix {
		noise.Pix[i] = uint8(r.Intn(256))
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, noise, nil); err != nil {
		t.Fatal(err)
	}
	corrupt := mediatest.BOMPDF(mediatest.Options{})
	corrupt = bytes.ReplaceAll(corrupt, []byte(" Tj"), []byte(" Tq"))
	for name, data := range map[string][]byte{"blank page": white, "noise": mediatest.PNG(noise), "noise jpeg": jb.Bytes(), "text never drawn": corrupt} {
		t.Run(name, func(t *testing.T) {
			p, err := o.Prepare(context.Background(), []media.Input{input(t, data)})
			var pe *media.PrepareError
			if !errors.As(err, &pe) || pe.Code != media.CodeUnreadable {
				t.Fatalf("err = %v, text = %q", err, p.Text)
			}
		})
	}
	if ents, _ := os.ReadDir(tmp); len(ents) != 0 {
		t.Fatalf("temporary files left behind: %v", ents)
	}
}

func TestRealMultiPageAndMixedUploadKeepFileAndPageLabels(t *testing.T) {
	o, tmp := realOCR(t)
	png := render(t, mediatest.BOMPDF(mediatest.Options{}), "150", "png")
	pdf := mediatest.BOMPDF(mediatest.Options{})
	p, err := o.Prepare(context.Background(), []media.Input{input(t, pdf), input(t, png)})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"=== FILE 1 PAGE 1 ===", "=== FILE 2 PAGE 1 ==="} {
		if !strings.Contains(p.Text, h) {
			t.Errorf("missing %s", h)
		}
	}
	if ents, _ := os.ReadDir(tmp); len(ents) != 0 {
		t.Fatalf("temporary files left behind: %v", ents)
	}
}

func TestRealCancellationStopsNativeWork(t *testing.T) {
	o, tmp := realOCR(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := o.Prepare(ctx, []media.Input{input(t, mediatest.BOMPDF(mediatest.Options{}))})
	if err == nil {
		t.Fatal("a cancelled request was prepared")
	}
	if ents, _ := os.ReadDir(tmp); len(ents) != 0 {
		t.Fatalf("temporary files left behind: %v", ents)
	}
}

// headerWrong counts header labels read differently from print (the
// classic "I" read as "l" is confident and undetectable from confidence).
func headerWrong(text string) int {
	got := cellsOf(text)
	n := 0
	if len(got) == 0 {
		return len(mediatest.Header)
	}
	for j, v := range mediatest.Header {
		if j >= len(got[0]) || got[0][j] != v && got[0][j] != "[unclear]" {
			n++
		}
	}
	return n
}

// WebP goes through the engine's own decoder (Leptonica); Go cannot decode
// WebP here, so the rotation retry does not apply to it. These tests record
// what the installed toolchain actually does; a refusal is a valid, safe
// outcome and is logged, never counted as support.
func TestRealWebPUprightAndRotated(t *testing.T) {
	o, _ := realOCR(t)
	for name, file := range map[string]string{"upright": "testdata/bom150.webp", "rotated 90": "testdata/bom150-rot90.webp"} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			p, err := o.Prepare(context.Background(), []media.Input{input(t, b)})
			var pe *media.PrepareError
			if errors.As(err, &pe) {
				t.Logf("%s webp: REFUSED %s after %v (safe; not supported by this toolchain)", name, pe.Code, time.Since(start).Round(time.Millisecond))
				if name == "upright" {
					t.Errorf("an upright WebP of the same table is not readable here: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			r := scoreText(p.Text)
			t.Logf("%s webp: exact=%d/%d flagged=%d spacing=%d wrong=%d in %v", name, r.hit, r.total, r.unclear, r.spacing, r.wrong, time.Since(start).Round(time.Millisecond))
			if r.wrong > 0 {
				t.Errorf("silent misread:\n%s", p.Text)
			}
		})
	}
}
