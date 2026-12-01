package media

import (
	"bytes"
	"context"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

var (
	reRotate   = regexp.MustCompile(`Rotate:\s+(\d+)`)
	reOrientCf = regexp.MustCompile(`Orientation confidence:\s+([0-9.]+)`)
)

// minOrientationConfidence is Tesseract's own score; below it an upright
// reading is kept rather than turning a page on a guess.
const minOrientationConfidence = 1.5

// orientation asks Tesseract's OSD model how far to turn the page clockwise.
// It returns 0 when the page looks upright or the model is not sure.
func (o *OCR) orientation(ctx context.Context, dir, path string) int {
	pctx, cancel := context.WithTimeout(ctx, o.cfg.PageTimeout)
	defer cancel()
	out, err := o.exec(pctx, dir, o.cfg.Tesseract, []string{path, "stdout", "--psm", "0", "-l", "osd"}, nil, true)
	if err != nil {
		return 0
	}
	m, c := reRotate.FindSubmatch(out), reOrientCf.FindSubmatch(out)
	if m == nil || c == nil {
		return 0
	}
	deg, _ := strconv.Atoi(string(m[1]))
	conf, _ := strconv.ParseFloat(string(c[1]), 64)
	if conf < minOrientationConfidence || (deg != 90 && deg != 180 && deg != 270) {
		return 0
	}
	return deg
}

// rotateFile writes the page turned clockwise by deg degrees as a grey PNG
// next to the original (inside the private directory) and returns its path.
func rotateFile(path string, deg int) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return "", false
	}
	bounds := img.Bounds()
	src := image.NewGray(bounds)
	draw.Draw(src, bounds, img, bounds.Min, draw.Src)
	w, h := bounds.Dx(), bounds.Dy()
	var dst *image.Gray
	switch deg {
	case 180:
		dst = image.NewGray(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetGray(w-1-x, h-1-y, src.GrayAt(bounds.Min.X+x, bounds.Min.Y+y))
			}
		}
	case 90: // clockwise
		dst = image.NewGray(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetGray(h-1-y, x, src.GrayAt(bounds.Min.X+x, bounds.Min.Y+y))
			}
		}
	case 270:
		dst = image.NewGray(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetGray(y, w-1-x, src.GrayAt(bounds.Min.X+x, bounds.Min.Y+y))
			}
		}
	default:
		return "", false
	}
	var out bytes.Buffer
	if png.Encode(&out, dst) != nil {
		return "", false
	}
	p := filepath.Join(filepath.Dir(path), "rot.png")
	if os.WriteFile(p, out.Bytes(), 0o600) != nil {
		return "", false
	}
	return p, true
}

// scaleFile enlarges a PNG or JPEG page by an integer factor (bilinear) into
// the private directory, for small print.
func scaleFile(path string, f int) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return "", false
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w*f > 12000 || h*f > 12000 || w*f*h*f > MaxPixels {
		return "", false
	}
	src := image.NewGray(bounds)
	draw.Draw(src, bounds, img, bounds.Min, draw.Src)
	dst := image.NewGray(image.Rect(0, 0, w*f, h*f))
	at := func(x, y int) float64 {
		x, y = min(max(x, 0), w-1), min(max(y, 0), h-1)
		return float64(src.Pix[y*src.Stride+x])
	}
	for y := 0; y < h*f; y++ {
		fy := (float64(y)+0.5)/float64(f) - 0.5
		y0 := int(math.Floor(fy))
		ty := fy - float64(y0)
		for x := 0; x < w*f; x++ {
			fx := (float64(x)+0.5)/float64(f) - 0.5
			x0 := int(math.Floor(fx))
			tx := fx - float64(x0)
			v := at(x0, y0)*(1-tx)*(1-ty) + at(x0+1, y0)*tx*(1-ty) + at(x0, y0+1)*(1-tx)*ty + at(x0+1, y0+1)*tx*ty
			dst.Pix[y*dst.Stride+x] = uint8(v + 0.5)
		}
	}
	var out bytes.Buffer
	if png.Encode(&out, dst) != nil {
		return "", false
	}
	p := filepath.Join(filepath.Dir(path), "up.png")
	if os.WriteFile(p, out.Bytes(), 0o600) != nil {
		return "", false
	}
	return p, true
}
