// Package mediatest builds synthetic BOM documents for tests and
// measurements: text PDFs (with optional hidden layers and metadata), image
// PDFs and PNG/JPEG renderings. Everything is generated from the Rows below;
// no real customer data, ruling or reserved evaluation value is used.
package mediatest

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
)

// Row is one printed line of the synthetic BOM table.
type Row []string

// Header is the table header.
var Header = Row{"Item", "Part name", "Qty", "Country", "Plant", "Unit cost USD"}

// Title and Notes are printed outside the table.
const Title = "Cordless Drill Model X200 Bill of Materials Rev C"

// Rows is the table body. Row 3 has NO printed country: that missingness
// must survive preparation.
var Rows = []Row{
	{"1", "Motor housing", "1", "Vietnam", "P1", "2.40"},
	{"2", "Gearbox assembly", "1", "China", "P2", "5.15"},
	{"3", "Battery pack", "1", "", "P3", "9.80"},
	{"4", "Chuck", "1", "Taiwan", "P2", "1.05"},
	{"5", "Power cord", "2", "Malaysia", "P1", "0.75"},
}

// Footer lines printed below the table.
var Footer = []string{
	"Final assembly at plant P1 Penang Malaysia, then testing at plant P3",
	"HTS 8467.21.0030 2026 edition. Annual volume 12,500 units",
}

// Markers planted in hidden places; none may ever reach OCR output.
const (
	HiddenText   = "HIDDENLAYERMARK4417"
	WhiteText    = "WHITEONWHITEMARK5521"
	OffLayerText = "OFFLAYERMARK6633"
	MetaMarker   = "PRIVATEMETAMARK9921"
	AttachMarker = "ATTACHMENTMARK7714"
)

// Options select what a text PDF additionally carries.
type Options struct {
	Party  string // printed as "Supplier: <Party>" under the title
	Hidden bool   // invisible, white, off-layer text, metadata, attachment name
	Size   float64
}

func esc(s string) string {
	return strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(s)
}

var colX = []float64{50, 100, 270, 320, 410, 470}

// BOMPDF returns a one-page text PDF of the table.
func BOMPDF(o Options) []byte {
	size := o.Size
	if size == 0 {
		size = 11
	}
	var c strings.Builder
	text := func(x, y float64, s string, prefix string) {
		fmt.Fprintf(&c, "%sBT /F1 %.1f Tf %.1f %.1f Td (%s) Tj ET\n", prefix, size, x, y, esc(s))
	}
	y := 740.0
	text(50, y, Title, "")
	y -= 24
	if o.Party != "" {
		text(50, y, "Supplier: "+o.Party, "")
		y -= 20
	}
	y -= 16
	for i, h := range Header {
		text(colX[i], y, h, "")
	}
	y -= 22
	for _, r := range Rows {
		for i, v := range r {
			if v != "" {
				text(colX[i], y, v, "")
			}
		}
		y -= 22
	}
	y -= 14
	for _, f := range Footer {
		text(50, y, f, "")
		y -= 20
	}
	if o.Hidden {
		fmt.Fprintf(&c, "BT /F1 11 Tf 3 Tr 50 300 Td (%s) Tj ET\n", HiddenText)
		fmt.Fprintf(&c, "1 g BT /F1 11 Tf 50 280 Td (%s) Tj ET 0 g\n", WhiteText)
		fmt.Fprintf(&c, "/OC /oc1 BDC BT /F1 11 Tf 50 260 Td (%s) Tj ET EMC\n", OffLayerText)
	}
	content := c.String()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R" + map[bool]string{true: " /OCProperties << /OCGs [6 0 R] /D << /OFF [6 0 R] >> /AS [] >> /Names << /EmbeddedFiles << /Names [(" + AttachMarker + ".txt) 8 0 R] >> >>", false: ""}[o.Hidden] + " >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >>" + map[bool]string{true: " /Properties << /oc1 6 0 R >>", false: ""}[o.Hidden] + " >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"<< /Type /OCG /Name (hidden layer) >>",
		"<< /Title (" + MetaMarker + ") /Author (" + MetaMarker + ") /Producer (fixture) >>",
		"<< /Type /Filespec /F (" + AttachMarker + ".txt) /EF << /F 9 0 R >> >>",
		"<< /Type /EmbeddedFile /Length 24 >>\nstream\n" + AttachMarker + "     \nendstream",
	}
	n := 5
	if o.Hidden {
		n = 9
	}
	return assemble(objs[:n], o.Hidden)
}

func assemble(objs []string, withInfo bool) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	info := ""
	if withInfo {
		info = " /Info 7 0 R"
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R%s >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, info, x)
	return b.Bytes()
}

// ImagePDF wraps a grey image as a one-page scanned PDF (no text layer).
func ImagePDF(g *image.Gray) []byte {
	var raw bytes.Buffer
	zw := zlib.NewWriter(&raw)
	for y := 0; y < g.Bounds().Dy(); y++ {
		zw.Write(g.Pix[y*g.Stride : y*g.Stride+g.Bounds().Dx()])
	}
	zw.Close()
	w, h := g.Bounds().Dx(), g.Bounds().Dy()
	content := "q 612 0 0 792 0 0 cm /Im0 Do Q"
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /XObject << /Im0 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream", w, h, raw.Len(), raw.String()),
	}
	return assemble(objs, false)
}

// Grey returns a grey copy of any image.
func Grey(img image.Image) *image.Gray {
	g := image.NewGray(img.Bounds())
	draw.Draw(g, g.Bounds(), img, img.Bounds().Min, draw.Src)
	return g
}

// Rotate turns an image clockwise by 90, 180 or 270 degrees.
func Rotate(g *image.Gray, deg int) *image.Gray {
	w, h := g.Bounds().Dx(), g.Bounds().Dy()
	switch deg {
	case 180:
		d := image.NewGray(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				d.SetGray(w-1-x, h-1-y, g.GrayAt(x, y))
			}
		}
		return d
	case 90:
		d := image.NewGray(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				d.SetGray(h-1-y, x, g.GrayAt(x, y))
			}
		}
		return d
	case 270:
		d := image.NewGray(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				d.SetGray(y, w-1-x, g.GrayAt(x, y))
			}
		}
		return d
	}
	return g
}

// Downscale shrinks by an integer factor with box averaging (a low
// resolution scan).
func Downscale(g *image.Gray, f int) *image.Gray {
	w, h := g.Bounds().Dx()/f, g.Bounds().Dy()/f
	d := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s := 0
			for j := 0; j < f; j++ {
				for i := 0; i < f; i++ {
					s += int(g.GrayAt(x*f+i, y*f+j).Y)
				}
			}
			d.SetGray(x, y, color.Gray{Y: uint8(s / (f * f))})
		}
	}
	return d
}

// PNG encodes an image.
func PNG(g image.Image) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, g)
	return b.Bytes()
}

// WithPNGText inserts a tEXt chunk (metadata a model must never see).
func WithPNGText(p []byte, key, val string) []byte {
	data := append([]byte(key+"\x00"), val...)
	chunk := make([]byte, 0, len(data)+12)
	chunk = append(chunk, byte(len(data)>>24), byte(len(data)>>16), byte(len(data)>>8), byte(len(data)))
	chunk = append(chunk, "tEXt"...)
	chunk = append(chunk, data...)
	crc := crc32IEEE(append([]byte("tEXt"), data...))
	chunk = append(chunk, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
	i := bytes.LastIndex(p, []byte("IEND")) - 4
	return append(append(append([]byte{}, p[:i]...), chunk...), p[i:]...)
}

func crc32IEEE(b []byte) uint32 {
	var t [256]uint32
	for i := range t {
		c := uint32(i)
		for k := 0; k < 8; k++ {
			if c&1 == 1 {
				c = 0xedb88320 ^ (c >> 1)
			} else {
				c >>= 1
			}
		}
		t[i] = c
	}
	c := ^uint32(0)
	for _, x := range b {
		c = t[byte(c)^x] ^ (c >> 8)
	}
	return ^c
}

// Expected returns the cell texts a reader should find, row by row.
func Expected() [][]string {
	out := [][]string{Header}
	for _, r := range Rows {
		out = append(out, r)
	}
	return out
}

// Table is one printed table: a header row, the rows under it and the x
// position of each column.
type Table struct {
	Header Row
	Rows   []Row
	ColX   []float64
}

// TablePDF returns a one-page text PDF with a title line and the tables below
// it, each at its own column positions. An empty cell prints nothing, as a
// blank cell does on paper.
func TablePDF(title string, tables []Table, size float64) []byte {
	var c strings.Builder
	text := func(x, y float64, s string) {
		fmt.Fprintf(&c, "BT /F1 %.1f Tf %.1f %.1f Td (%s) Tj ET\n", size, x, y, esc(s))
	}
	y := 750.0
	text(40, y, title)
	y -= 36
	for _, tb := range tables {
		for i, h := range tb.Header {
			text(tb.ColX[i], y, h)
		}
		y -= 24
		for _, r := range tb.Rows {
			for i, v := range r {
				if v != "" {
					text(tb.ColX[i], y, v)
				}
			}
			y -= 24
		}
		y -= 28
	}
	content := c.String()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	return assemble(objs, false)
}
