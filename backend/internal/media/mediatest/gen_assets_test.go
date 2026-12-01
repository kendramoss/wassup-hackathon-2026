package mediatest_test

import (
	"bytes"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media/mediatest"
)

// TestRegenerateAssets rewrites the checked-in synthetic scans in
// ../testdata from the generated BOM. It needs the native pdftoppm and cwebp,
// runs only with UNDE_REGEN_ASSETS=1, and is never part of the normal suite.
func TestRegenerateAssets(t *testing.T) {
	if os.Getenv("UNDE_REGEN_ASSETS") != "1" {
		t.Skip("set UNDE_REGEN_ASSETS=1 to regenerate ../testdata")
	}
	dir := t.TempDir()
	pdf := filepath.Join(dir, "bom.pdf")
	if err := os.WriteFile(pdf, mediatest.BOMPDF(mediatest.Options{}), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "bom")
	if b, err := exec.Command("pdftoppm", "-r", "150", "-gray", "-singlefile", "-png", pdf, out).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	pngBytes, err := os.ReadFile(out + ".png")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("../testdata/bom150.png", pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("cwebp", "-q", "90", out+".png", "-o", "../testdata/bom150.webp").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatal(err)
	}
	rot := filepath.Join(dir, "rot.png")
	if err := os.WriteFile(rot, mediatest.PNG(mediatest.Rotate(mediatest.Grey(img), 90)), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("cwebp", "-q", "90", rot, "-o", "../testdata/bom150-rot90.webp").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
}
