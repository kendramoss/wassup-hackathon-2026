package bom

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// Limits of one workbook or CSV read by ReadSheets. They are aggregate: the
// legacy ReadRows keeps its own first-sheet limits.
const (
	maxSheetFileBytes   = 5 << 20
	maxVisibleSheets    = 10
	maxSheetEntries     = 64
	maxScannedRows      = 1000
	maxScannedCells     = 64000
	maxSheetMergeRanges = 1000
)

// ErrLimit marks a refusal because a file exceeds a size or count limit.
// It wraps ErrInvalid and never carries file content.
var ErrLimit = fmt.Errorf("%w: the file is too large or too complex", ErrInvalid)

func limitErr(what string) error { return fmt.Errorf("%w: %s", ErrLimit, what) }

// CellRange is a rectangle of original 1-based sheet coordinates.
type CellRange struct{ FirstRow, FirstCol, LastRow, LastCol int }

// Sheet is one visible sheet. Rows holds only visible, non-empty rows and
// visible columns, every row aligned to Columns. RowNumbers and Columns are the
// original 1-based positions of those rows and columns, and Merges are
// original-coordinate ranges whose data sits only in the top-left cell. The
// sheet's Title is its visible tab name, kept for local classification only:
// it must be sanitized like any other visible text before it leaves the
// server, and is never put in an error or log.
type Sheet struct {
	Title      string
	Rows       [][]string
	RowNumbers []int
	Columns    []int
	Merges     []CellRange
}

type scanBudget struct{ rows, cells int }

func (b *scanBudget) row(n int) error {
	b.rows++
	b.cells += n
	if b.rows > maxScannedRows {
		return limitErr("too many rows")
	}
	if b.cells > maxScannedCells {
		return limitErr("too many cells")
	}
	return nil
}

// ReadSheets reads every visible sheet of an .xlsx file, or the one sheet of a
// CSV file, under the same visibility policy as ReadRows (hidden sheets, rows
// and columns, formula text, comments, properties, defined names, links and
// macros are never read) plus aggregate limits. A file over the byte limit is
// refused, never truncated. Errors are fixed and value-free.
func ReadSheets(ctx context.Context, r io.Reader) ([]Sheet, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxSheetFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: the file could not be read", ErrInvalid)
	}
	if len(b) > maxSheetFileBytes {
		return nil, limitErr("the file is over the size limit")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if bytes.HasPrefix(b, []byte("PK\x03\x04")) {
		return readWorkbook(ctx, b)
	}
	return readCSVSheet(ctx, b)
}

func readWorkbook(ctx context.Context, b []byte) ([]Sheet, error) {
	f, err := excelize.OpenReader(bytes.NewReader(b), excelize.Options{UnzipSizeLimit: maxUnzipBytes, UnzipXMLSizeLimit: maxUnzipXMLBytes})
	if err != nil {
		return nil, fmt.Errorf("%w: not a readable Excel file", ErrInvalid)
	}
	defer f.Close()
	names := f.GetSheetList()
	if len(names) > maxSheetEntries {
		return nil, limitErr("too many sheets")
	}
	var visible []string
	for _, n := range names {
		if vis, verr := f.GetSheetVisible(n); verr == nil && vis {
			visible = append(visible, n)
		}
	}
	if len(visible) == 0 {
		return nil, fmt.Errorf("%w: the Excel file has no visible sheet", ErrInvalid)
	}
	if len(visible) > maxVisibleSheets {
		return nil, limitErr("too many visible sheets")
	}
	var budget scanBudget
	out := make([]Sheet, 0, len(visible))
	for _, name := range visible {
		s, err := readWorkbookSheet(ctx, f, name, &budget)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func readWorkbookSheet(ctx context.Context, f *excelize.File, sheet string, budget *scanBudget) (Sheet, error) {
	hiddenCol := make([]bool, maxSheetCols)
	var visCols []int
	for i := range hiddenCol {
		if name, nerr := excelize.ColumnNumberToName(i + 1); nerr == nil {
			if vis, verr := f.GetColVisible(sheet, name); verr == nil && !vis {
				hiddenCol[i] = true
			}
		}
		if !hiddenCol[i] {
			visCols = append(visCols, i+1)
		}
	}
	rs, err := f.Rows(sheet)
	if err != nil {
		return Sheet{}, fmt.Errorf("%w: the Excel sheet could not be read", ErrInvalid)
	}
	defer rs.Close()
	var rows [][]string
	var nums []int
	width, rowNo := 0, 0
	for rs.Next() {
		rowNo++
		if err := ctx.Err(); err != nil {
			return Sheet{}, err
		}
		cols, err := rs.Columns()
		if err != nil {
			return Sheet{}, fmt.Errorf("%w: the Excel sheet could not be read", ErrInvalid)
		}
		if err := budget.row(min(len(cols), maxSheetCols)); err != nil {
			return Sheet{}, err
		}
		if rs.GetRowOpts().Hidden {
			continue
		}
		cols, err = visibleColumns(cols, hiddenCol, rowNo)
		if err != nil {
			return Sheet{}, err
		}
		cols = trimBlankTail(cols)
		if len(cols) == 0 {
			continue
		}
		width = max(width, len(cols))
		rows, nums = append(rows, cols), append(nums, rowNo)
	}
	if err := rs.Error(); err != nil {
		return Sheet{}, fmt.Errorf("%w: the Excel sheet could not be read", ErrInvalid)
	}
	merges, err := sheetMerges(f, sheet)
	if err != nil {
		return Sheet{}, err
	}
	s := finishSheet(rows, nums, width, visCols, merges)
	s.Title = sheet
	return s, nil
}

func sheetMerges(f *excelize.File, sheet string) ([]CellRange, error) {
	mc, err := f.GetMergeCells(sheet, true)
	if err != nil {
		return nil, fmt.Errorf("%w: the Excel sheet could not be read", ErrInvalid)
	}
	if len(mc) > maxSheetMergeRanges {
		return nil, limitErr("too many merged ranges")
	}
	var out []CellRange
	for _, m := range mc {
		a, z, ok := strings.Cut(m[0], ":")
		if !ok {
			continue
		}
		c1, r1, e1 := excelize.CellNameToCoordinates(a)
		c2, r2, e2 := excelize.CellNameToCoordinates(z)
		if e1 != nil || e2 != nil {
			continue
		}
		out = append(out, CellRange{FirstRow: min(r1, r2), FirstCol: min(c1, c2), LastRow: max(r1, r2), LastCol: max(c1, c2)})
	}
	return out, nil
}

func readCSVSheet(ctx context.Context, b []byte) ([]Sheet, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return nil, fmt.Errorf("%w: the file is not a CSV text file; send a CSV or .xlsx", ErrInvalid)
	}
	cr := csv.NewReader(bytes.NewReader(b))
	cr.FieldsPerRecord = -1
	// Spaces before a field are data, not padding: a field written as
	// `a, "b"` (a quote after a space) is malformed and refused, never altered.
	var budget scanBudget
	var rows [][]string
	var nums []int
	width := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cols, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: not a readable CSV file (check the quotes and separators)", ErrInvalid)
		}
		// The row number is the physical line the record starts on, as a
		// spreadsheet would show it: blank lines count and a quoted field
		// that spans lines moves the next record down.
		rowNo, _ := cr.FieldPos(0)
		if err := budget.row(min(len(cols), maxSheetCols)); err != nil {
			return nil, err
		}
		cols, err = visibleColumns(cols, nil, rowNo)
		if err != nil {
			return nil, err
		}
		cols = trimBlankTail(cols)
		if len(cols) == 0 {
			continue
		}
		width = max(width, len(cols))
		rows, nums = append(rows, cols), append(nums, rowNo)
	}
	visCols := make([]int, maxSheetCols)
	for i := range visCols {
		visCols[i] = i + 1
	}
	return []Sheet{finishSheet(rows, nums, width, visCols, nil)}, nil
}

// trimBlankTail drops trailing empty cells; interior blanks stay.
func trimBlankTail(cols []string) []string {
	n := len(cols)
	for n > 0 && strings.TrimSpace(cols[n-1]) == "" {
		n--
	}
	return cols[:n]
}

// finishSheet pads every row to the sheet width so cells stay aligned to their
// original columns.
func finishSheet(rows [][]string, nums []int, width int, visCols []int, merges []CellRange) Sheet {
	for i, r := range rows {
		if len(r) < width {
			rows[i] = append(r, make([]string, width-len(r))...)
		}
	}
	return Sheet{Rows: rows, RowNumbers: nums, Columns: append([]int(nil), visCols[:min(width, len(visCols))]...), Merges: merges}
}
