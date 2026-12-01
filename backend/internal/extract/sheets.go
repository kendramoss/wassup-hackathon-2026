package extract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/unicode/norm"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/bom"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// Spreadsheet source types. They are read by bom.ReadSheets and never reach
// the OCR preparer or a model as bytes.
const (
	XLSXMIME = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	CSVMIME  = "text/csv"
)

const maxSheetText = 400_000

func isSheet(in media.Info) bool { return in.MIMEType == XLSXMIME || in.MIMEType == CSVMIME }

// prepareSheets renders the visible sheets of one spreadsheet file as text in
// the OCR dialect: "=== FILE n SHEET m ===", the visible columns, merged
// ranges and "L<row>: cell | cell" lines with original row numbers, "(blank)"
// for an empty cell. A cell that could be mistaken for structure (it holds
// "|", a quote, a backslash, a control character, edge spaces or a marker
// word, or any character a compatibility fold would change) is written as a quoted Go string, so cell content can never start a
// line or add a column. The sheet title is a scoped caption for the privacy
// compiler to sanitize like any other visible text.
func prepareSheets(ctx context.Context, sheets []bom.Sheet, file int) (media.Prepared, error) {
	if len(sheets) > media.MaxPDFPages {
		return media.Prepared{}, &media.PrepareError{Code: media.CodeTooComplex}
	}
	var b strings.Builder
	for si, s := range sheets {
		if err := ctx.Err(); err != nil {
			return media.Prepared{}, err
		}
		fmt.Fprintf(&b, "=== FILE %d SHEET %d ===\n", file, si+1)
		if s.Title != "" {
			b.WriteString("SHEET TITLE: " + encodeCell(s.Title) + "\n")
		}
		if len(s.Rows) == 0 {
			b.WriteString("(no visible cells)\n\n")
			continue
		}
		names := make([]string, len(s.Columns))
		for i, c := range s.Columns {
			n, err := excelize.ColumnNumberToName(c)
			if err != nil {
				return media.Prepared{}, &media.PrepareError{Code: media.CodeUnreadable}
			}
			names[i] = n
		}
		b.WriteString("COLUMNS: " + strings.Join(names, " | ") + "\n")
		for _, m := range s.Merges {
			a, e1 := excelize.CoordinatesToCellName(m.FirstCol, m.FirstRow)
			z, e2 := excelize.CoordinatesToCellName(m.LastCol, m.LastRow)
			if e1 == nil && e2 == nil {
				b.WriteString("MERGE: " + a + ":" + z + "\n")
			}
		}
		for i, row := range s.Rows {
			if i >= len(s.RowNumbers) {
				return media.Prepared{}, &media.PrepareError{Code: media.CodeUnreadable}
			}
			cells := make([]string, len(row))
			for j, c := range row {
				cells[j] = encodeCell(c)
			}
			fmt.Fprintf(&b, "L%d: %s\n", s.RowNumbers[i], strings.Join(cells, " | "))
			if b.Len() > maxSheetText {
				return media.Prepared{}, &media.PrepareError{Code: media.CodeTooComplex}
			}
		}
		b.WriteString("\n")
		if b.Len() > maxSheetText {
			return media.Prepared{}, &media.PrepareError{Code: media.CodeTooComplex}
		}
	}
	return media.Prepared{Text: b.String()}, nil
}

// encodeCell writes one cell: "(blank)" when empty, plain when it is safe,
// otherwise a quoted string that decodes back to the exact value.
func encodeCell(c string) string {
	if c == "" {
		return "(blank)"
	}
	if c == "(blank)" || c == "[unclear]" || strings.TrimSpace(c) != c || strings.ContainsAny(c, `|"\`) || strings.Contains(c, "===") || norm.NFKC.String(c) != c {
		return strconv.Quote(c)
	}
	for _, r := range c {
		if r != ' ' && !unicode.IsPrint(r) {
			return strconv.Quote(c)
		}
	}
	return c
}

var fileHeader = regexp.MustCompile(`(?m)^=== FILE (\d+) PAGE (\d+) ===$`)

func sheetErr(err error) error {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, bom.ErrLimit):
		return &media.PrepareError{Code: media.CodeTooComplex}
	}
	return &media.PrepareError{Code: media.CodeUnreadable}
}

// prepareMixed reads spreadsheet files locally and sends only the images and
// PDFs to the OCR preparer. File numbers are the positions in the upload.
func (x *Extractor) prepareMixed(ctx context.Context, files []File) (media.Prepared, error) {
	var mediaIdx []int
	var inputs []media.Input
	units := 0
	for i, f := range files {
		if !isSheet(f.Info) {
			mediaIdx = append(mediaIdx, i)
			inputs = append(inputs, media.Input{Info: f.Info, Data: f.Data})
			units += max(f.Info.Pages, 1)
		}
	}
	if len(mediaIdx) > 0 && x.prep == nil {
		return media.Prepared{}, &media.PrepareError{Code: media.CodeUnavailable}
	}
	rendered := map[int]string{}
	for i, f := range files {
		if !isSheet(f.Info) {
			continue
		}
		sheets, err := bom.ReadSheets(ctx, bytes.NewReader(f.Data))
		if err != nil {
			return media.Prepared{}, sheetErr(err)
		}
		if units += len(sheets); units > media.MaxPDFPages {
			return media.Prepared{}, &media.PrepareError{Code: media.CodeTooComplex}
		}
		p, err := prepareSheets(ctx, sheets, i+1)
		if err != nil {
			return media.Prepared{}, err
		}
		rendered[i] = p.Text
	}
	var out media.Prepared
	if len(mediaIdx) > 0 {
		if units > media.MaxPDFPages {
			return media.Prepared{}, &media.PrepareError{Code: media.CodeTooComplex}
		}
		mp, err := x.prep.Prepare(ctx, inputs)
		if err != nil {
			return media.Prepared{}, err
		}
		out = mp
		for i := range out.Unreadable {
			out.Unreadable[i].File = remap(mediaIdx, out.Unreadable[i].File)
		}
		for i := range out.Pages {
			out.Pages[i].File = remap(mediaIdx, out.Pages[i].File)
		}
		for i := range out.Tables {
			out.Tables[i].File = remap(mediaIdx, out.Tables[i].File)
		}
		for n, seg := range splitPages(mp.Text, mediaIdx) {
			rendered[n] += seg
		}
	}
	var text strings.Builder
	for i := range files {
		text.WriteString(rendered[i])
	}
	out.Text = text.String()
	return out, nil
}

func remap(idx []int, n int) int {
	if n >= 1 && n <= len(idx) {
		return idx[n-1] + 1
	}
	return n
}

// splitPages cuts OCR text at its page headers and renumbers each file to its
// position in the upload, returning the text of each original file index.
func splitPages(text string, idx []int) map[int]string {
	out := map[int]string{}
	locs := fileHeader.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		if text != "" {
			out[idx[0]] = text
		}
		return out
	}
	for k, l := range locs {
		end := len(text)
		if k+1 < len(locs) {
			end = locs[k+1][0]
		}
		n, _ := strconv.Atoi(text[l[2]:l[3]])
		page := text[l[4]:l[5]]
		orig := remap(idx, n)
		out[orig-1] += fmt.Sprintf("=== FILE %d PAGE %s ===", orig, page) + text[l[1]:end]
	}
	return out
}
