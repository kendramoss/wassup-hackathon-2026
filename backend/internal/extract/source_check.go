package extract

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// SpreadsheetMaxBytes is the size limit of one spreadsheet file (bom keeps the
// same limit when it reads it).
const SpreadsheetMaxBytes = 5 << 20

const (
	maxZipEntries   = 2000
	maxZipDeclared  = 64 << 20
	maxContentTypes = 1 << 20
	workbookMain    = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"
)

// CheckSource checks one upload to /v1/sources by its bytes alone: an image or
// PDF as media.Budget.Check does, an .xlsx workbook, or a CSV text file. The
// file name and the Content-Type claim are never read. A zip that is not a
// plain workbook (a docx, a macro-enabled or binary workbook, any other
// archive) and text that is not a well-formed CSV with a multi-column record
// are refused. Errors name no content.
func CheckSource(bg *media.Budget, b []byte) (media.Info, error) {
	if len(b) == 0 || media.Sniff(b) != "" {
		return bg.Check(b)
	}
	if len(b) > SpreadsheetMaxBytes {
		return media.Info{}, fmt.Errorf("%w: a spreadsheet can be at most %d MB", media.ErrRejected, SpreadsheetMaxBytes>>20)
	}
	if bytes.HasPrefix(b, []byte("PK\x03\x04")) {
		if err := checkWorkbook(b); err != nil {
			return media.Info{}, err
		}
		return media.Info{MIMEType: XLSXMIME, Bytes: len(b)}, nil
	}
	if err := checkCSV(b); err != nil {
		return media.Info{}, err
	}
	return media.Info{MIMEType: CSVMIME, Bytes: len(b)}, nil
}

func unsupportedSource() error {
	return fmt.Errorf("%w: send a PNG, JPEG or WebP image, a PDF, a CSV file or an .xlsx workbook", media.ErrUnsupported)
}

func checkWorkbook(b []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return fmt.Errorf("%w: the Excel file could not be read", media.ErrRejected)
	}
	if len(zr.File) > maxZipEntries {
		return fmt.Errorf("%w: the Excel file has too many parts", media.ErrRejected)
	}
	var declared uint64
	var types *zip.File
	workbook := false
	for _, f := range zr.File {
		declared += f.UncompressedSize64
		name := strings.ToLower(f.Name)
		switch {
		case name == "[content_types].xml":
			types = f
		case name == "xl/workbook.xml":
			workbook = true
		case strings.Contains(name, "vbaproject") || strings.HasSuffix(name, ".bin") && strings.HasPrefix(name, "xl/"):
			return fmt.Errorf("%w: macro-enabled and binary workbooks are not accepted; save a plain .xlsx", media.ErrRejected)
		}
	}
	if declared > maxZipDeclared {
		return fmt.Errorf("%w: the Excel file is too large when unpacked", media.ErrRejected)
	}
	if types == nil || !workbook {
		return unsupportedSource()
	}
	rc, err := types.Open()
	if err != nil {
		return fmt.Errorf("%w: the Excel file could not be read", media.ErrRejected)
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, maxContentTypes+1))
	if err != nil || len(raw) > maxContentTypes {
		return fmt.Errorf("%w: the Excel file could not be read", media.ErrRejected)
	}
	ct := string(raw)
	if strings.Contains(strings.ToLower(ct), "macroenabled") || !strings.Contains(ct, workbookMain) {
		return fmt.Errorf("%w: macro-enabled and binary workbooks are not accepted; save a plain .xlsx", media.ErrRejected)
	}
	return nil
}

func checkCSV(b []byte) error {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return unsupportedSource()
	}
	cr := csv.NewReader(bytes.NewReader(b))
	cr.FieldsPerRecord = -1
	multi := false
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: not a readable CSV file (check the quotes and separators)", media.ErrRejected)
		}
		if len(rec) >= 2 {
			multi = true
		}
	}
	if !multi {
		return unsupportedSource()
	}
	return nil
}
