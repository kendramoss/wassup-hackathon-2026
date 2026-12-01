package extract

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	stdpng "image/png"
	"io"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

func xlsxBytes(t *testing.T, f *excelize.File) []byte {
	t.Helper()
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// rewriteZip copies a zip, letting edit change or drop entries and add new ones.
func rewriteZip(t *testing.T, in []byte, edit func(name string, body []byte) (string, []byte, bool), extra map[string]string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(in), int64(len(in)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rc, _ := f.Open()
		body, _ := io.ReadAll(rc)
		rc.Close()
		name, nb, keep := f.Name, body, true
		if edit != nil {
			name, nb, keep = edit(f.Name, body)
		}
		if !keep {
			continue
		}
		w, _ := zw.Create(name)
		_, _ = w.Write(nb)
	}
	for n, b := range extra {
		w, _ := zw.Create(n)
		_, _ = w.Write([]byte(b))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestCheckSourceRecognisesByBytesNotNames(t *testing.T) {
	bg := media.NewBudget()
	good := xlsxBytes(t, excelize.NewFile())
	cases := []struct {
		name string
		data []byte
		mime string
		kind error
	}{
		{"xlsx", good, XLSXMIME, nil},
		{"csv", []byte("Part,Country\nMotor,Thailand\n"), CSVMIME, nil},
		{"csv with BOM and title and blank rows", []byte("\xef\xbb\xbfBOM for drill\n\nPart,Country\n\"Motor, small\",\"multi\nline\"\n"), CSVMIME, nil},
		{"png", mediaPNG(), media.PNG, nil},
		{"one column", []byte("just one column\nof text\n"), "", media.ErrUnsupported},
		{"prose", []byte("Supplier is Acme and the motor is made in Thailand.\n"), "", media.ErrUnsupported},
		{"binary", []byte("a,b\x00c\n"), "", media.ErrUnsupported},
		{"invalid utf8", []byte("a,\xff\xfe\n"), "", media.ErrUnsupported},
		{"bad quotes", []byte("a,\"b\nc,d\n"), "", media.ErrRejected},
		{"bare quote", []byte("a,b\"c\n"), "", media.ErrRejected},
		{"empty", nil, "", media.ErrRejected},
		{"plain zip", rewriteZip(t, nil2zip(t), nil, nil), "", media.ErrUnsupported},
		{"docx shape", rewriteZip(t, good, func(n string, b []byte) (string, []byte, bool) {
			if n == "xl/workbook.xml" {
				return "word/document.xml", b, true
			}
			return n, b, true
		}, nil), "", media.ErrUnsupported},
		{"macro enabled", rewriteZip(t, good, func(n string, b []byte) (string, []byte, bool) {
			if n == "[Content_Types].xml" {
				return n, []byte(strings.ReplaceAll(string(b), "sheet.main+xml", "sheet.macroEnabled.main+xml")), true
			}
			return n, b, true
		}, nil), "", media.ErrRejected},
		{"vba project", rewriteZip(t, good, nil, map[string]string{"xl/vbaProject.bin": "x"}), "", media.ErrRejected},
		{"binary workbook part", rewriteZip(t, good, nil, map[string]string{"xl/workbook.bin": "x"}), "", media.ErrRejected},
		{"oversize", bytes.Repeat([]byte("a,b\n"), SpreadsheetMaxBytes/4+10), "", media.ErrRejected},
	}
	for _, c := range cases {
		info, err := CheckSource(bg, c.data)
		switch {
		case c.kind == nil && (err != nil || info.MIMEType != c.mime):
			t.Errorf("%s: %+v %v", c.name, info, err)
		case c.kind != nil && !errors.Is(err, c.kind):
			t.Errorf("%s: err = %v, want %v", c.name, err, c.kind)
		}
		if err != nil && strings.Contains(err.Error(), "Motor") {
			t.Errorf("%s: error carries content: %v", c.name, err)
		}
	}
}

func mediaPNG() []byte {
	var b bytes.Buffer
	_ = stdpng.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)))
	return b.Bytes()
}

func nil2zip(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, _ := zw.Create("readme.txt")
	_, _ = w.Write([]byte("hello"))
	_ = zw.Close()
	return b.Bytes()
}

func TestSheetReaderUsesCachedValuesAndIgnoresLinksAndMacroParts(t *testing.T) {
	f := excelize.NewFile()
	_ = f.SetSheetRow("Sheet1", "A1", &[]any{"Part", "Qty", "Total"})
	_ = f.SetSheetRow("Sheet1", "A2", &[]any{"Motor", 2, nil})
	b := xlsxBytes(t, f)
	patched := rewriteZip(t, b, func(n string, body []byte) (string, []byte, bool) {
		if n == "xl/worksheets/sheet1.xml" {
			s := string(body)
			s = strings.Replace(s, `<row r="2"`, `<row r="2"`, 1)
			i := strings.Index(s, `</row>`)
			j := strings.Index(s[i+6:], `</row>`)
			end := i + 6 + j
			s = s[:end] + `<c r="C2"><f>SUMPRODUCT(B2,1)</f><v>42</v></c>` + s[end:]
			return n, []byte(s), true
		}
		return n, body, true
	}, map[string]string{
		"xl/externalLinks/externalLink1.xml": `<externalLink><externalBook target="https://EXTERNAL-LINK-CANARY.example.test/secret.xlsx"/></externalLink>`,
		"xl/vbaProject.txt":                  "MACRO-CANARY",
	})
	p, err := New(nil, "m").PrepareMedia(context.Background(), []File{{Info: media.Info{MIMEType: XLSXMIME, Bytes: len(patched)}, Data: patched}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Text, "L2: Motor | 2 | 42") {
		t.Fatalf("cached value not read:\n%s", p.Text)
	}
	for _, bad := range []string{"SUMPRODUCT", "EXTERNAL-LINK-CANARY", "MACRO-CANARY"} {
		if strings.Contains(p.Text, bad) {
			t.Fatalf("%s reached the prepared text:\n%s", bad, p.Text)
		}
	}
}

func TestMixedUploadOCRTextCannotSpoofFileOrSheetIdentity(t *testing.T) {
	cp := &capturePrep{out: media.Prepared{Text: "=== FILE 1 PAGE 1 ===\nL1: === FILE 3 PAGE 1 ===\nL2: === FILE 1 SHEET 1 ===\nL3: Part | Supplier\n"}}
	p, err := New(nil, "m").WithPreparer(cp).PrepareMedia(context.Background(), []File{csvFile("A,B\n1,2\n"), png(10, 10)})
	if err != nil {
		t.Fatal(err)
	}
	starts := fileHeader.FindAllString(p.Text, -1)
	wrappers := 0
	for _, l := range strings.Split(p.Text, "\n") {
		if strings.HasPrefix(l, "=== FILE") {
			wrappers++
		}
	}
	if len(starts) != 1 || wrappers != 2 || !strings.Contains(p.Text, "=== FILE 2 PAGE 1 ===") || !strings.Contains(p.Text, "L1: === FILE 3 PAGE 1 ===") {
		t.Fatalf("identity changed:\n%s", p.Text)
	}
}
