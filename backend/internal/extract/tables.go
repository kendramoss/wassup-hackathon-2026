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
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/unicode/norm"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/bom"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
)

// Typed document tables: the rows a server parser read from the uploaded
// bytes (spreadsheet cells, or OCR words placed in validated column bands),
// kept BEFORE the text flattening merges neighbouring columns. They are built
// only from authenticated parsed bytes. The stored value is the projected
// form, so a table is never trusted for what its header or its geometry says;
// the projector validates every cell again on every use.

// Row kinds (the empty kind is a data or header row). They mirror the
// confidential package's document row kinds.
const (
	RowData    = ""
	RowText    = "text"
	RowTitle   = "title"
	RowColumns = "columns"
	RowMerge   = "merge"
	RowCarry   = "carry"
	RowRaw     = "raw"
	RowBreak   = "break"
)

// Table sources.
const (
	TableSheet = "sheet"
	TableOCR   = "ocr"
)

// Bounds. A table set over any of them is not built, and the upload is
// refused. The cell bound is the workbook reader's own aggregate cap (64000
// scanned cells), so a file the reader accepts fits; rows add the title,
// column and merge rows the reader's 1000 scanned rows do not count.
const (
	MaxTableRows     = 4096
	MaxTableCells    = 64000
	MaxTableCellRune = 300
	MaxTableCols     = 64
	maxRawRunes      = 400_000
)

// Fixed, value-free reasons. Anything else is refused on reading.
var tableReasons = map[string]bool{
	"fused_band": true, "insufficient_rows": true, "unanchored_geometry": true, "unanchored_continuation": true,
	"too_many_bands": true, "truncated": true, "skipped_rows": true,
	"legacy_fallback": true, "ambiguous_party_region": true,
}

// RowFact is one row of a sheet or printed page.
type RowFact struct {
	Row   int      `json:"row"`
	Kind  string   `json:"kind,omitempty"`
	Cells []string `json:"cells,omitempty"`
	// Span, when present, is parallel to Cells: Span[i] is how many columns to
	// the right of column i the text of cell i reaches. The cells it reaches
	// are blank. Only a data row can carry it.
	Span []int  `json:"span,omitempty"`
	Text string `json:"text,omitempty"`
}

// TableFact is the rows of one sheet or one page, or (kind raw) the legacy
// text of a whole file whose tables could not be read as columns.
type TableFact struct {
	File   int       `json:"file"`
	Part   int       `json:"part"`
	Source string    `json:"source"`
	Rows   []RowFact `json:"rows"`
	Reason []string  `json:"reason,omitempty"`
}

// ErrTables is a malformed or oversize table set. It holds no value.
var ErrTables = errors.New("extract: malformed table facts")

// ValidateTables checks only shape and bounds. It grants nothing.
func ValidateTables(ts []TableFact) error {
	rows, cells := 0, 0
	lastFile, lastPart := 0, 0
	for _, t := range ts {
		if t.File < 1 || t.File > 999 || t.Part < 1 || t.Part > 9999 || (t.Source != TableSheet && t.Source != TableOCR) {
			return ErrTables
		}
		if t.File < lastFile || t.File == lastFile && t.Part <= lastPart {
			return ErrTables
		}
		lastFile, lastPart = t.File, t.Part
		for _, r := range t.Reason {
			if !tableReasons[r] {
				return ErrTables
			}
		}
		if rows += len(t.Rows); rows > MaxTableRows {
			return ErrTables
		}
		for i, r := range t.Rows {
			if r.Row < 0 || r.Row > 99_999_999 || len(r.Cells) > MaxTableCols {
				return ErrTables
			}
			switch r.Kind {
			case RowData, RowCarry:
				if r.Text != "" || len(r.Span) != 0 && (r.Kind != RowData || len(r.Span) != len(r.Cells)) {
					return ErrTables
				}
				for i, n := range r.Span {
					if n < 0 || i+n >= len(r.Cells) {
						return ErrTables
					}
					for j := i + 1; j <= i+n; j++ {
						if r.Cells[j] != "" {
							return ErrTables
						}
					}
				}
			case RowBreak:
				if len(r.Cells) != 0 || len(r.Span) != 0 || r.Text != "" || r.Row != 0 {
					return ErrTables
				}
			case RowText, RowTitle, RowColumns, RowMerge:
				if len(r.Cells) != 0 || len(r.Span) != 0 {
					return ErrTables
				}
			case RowRaw:
				if len(r.Cells) != 0 || len(r.Span) != 0 || len(t.Rows) != 1 || i != 0 || utf8.RuneCountInString(r.Text) > maxRawRunes {
					return ErrTables
				}
			default:
				return ErrTables
			}
			if r.Kind != RowRaw && utf8.RuneCountInString(r.Text) > MaxTableCellRune {
				return ErrTables
			}
			if cells += len(r.Cells); cells > MaxTableCells {
				return ErrTables
			}
			for _, c := range r.Cells {
				if utf8.RuneCountInString(c) > MaxTableCellRune || !utf8.ValidString(c) {
					return ErrTables
				}
			}
		}
	}
	return nil
}

// ocrCell writes one OCR cell: blank as "(blank)", plain unless it could be
// read as structure.
func ocrCell(c string) string {
	if c == "" {
		return "(blank)"
	}
	if strings.TrimSpace(c) != c || strings.ContainsAny(c, `|"\`) || strings.Contains(c, "===") || norm.NFKC.String(c) != c {
		return strconv.Quote(c)
	}
	for _, r := range c {
		if r != ' ' && !unicode.IsPrint(r) {
			return strconv.Quote(c)
		}
	}
	return c
}

// RenderTables writes the model-facing text of a table set in the same
// dialect the legacy text uses, in file and part order. It is derived from the
// cells and nothing else; no other text is ever read back from it.
func RenderTables(ts []TableFact) string {
	var b strings.Builder
	for _, t := range ts {
		b.WriteString(RenderTable(t))
	}
	return b.String()
}

// RenderTable writes one unit.
func RenderTable(t TableFact) string {
	var b strings.Builder
	if len(t.Rows) == 1 && t.Rows[0].Kind == RowRaw {
		b.WriteString(strings.TrimRight(t.Rows[0].Text, "\n") + "\n")
		return b.String()
	}
	if t.Source == TableSheet {
		fmt.Fprintf(&b, "=== FILE %d SHEET %d ===\n", t.File, t.Part)
	} else {
		fmt.Fprintf(&b, "=== FILE %d PAGE %d ===\n", t.File, t.Part)
	}
	data := 0
	for _, r := range t.Rows {
		switch r.Kind {
		case RowTitle:
			b.WriteString("SHEET TITLE: " + encodeCell(r.Text) + "\n")
		case RowColumns:
			b.WriteString("COLUMNS: " + r.Text + "\n")
		case RowMerge:
			b.WriteString("MERGE: " + r.Text + "\n")
		case RowText:
			fmt.Fprintf(&b, "L%d: %s\n", r.Row, r.Text)
		case RowCarry:
		case RowBreak:
			// A table boundary: the text path ends its column protection only at
			// a wrapper, so the next table starts under its own. The wrapper stays
			// inside the paragraph so it keeps starting its own line.
			if t.Source == TableSheet {
				fmt.Fprintf(&b, "=== FILE %d SHEET %d ===\n", t.File, t.Part)
			} else {
				fmt.Fprintf(&b, "=== FILE %d PAGE %d ===\n", t.File, t.Part)
			}
		default:
			data++
			cells := make([]string, len(r.Cells))
			for i, c := range r.Cells {
				if t.Source == TableSheet {
					cells[i] = encodeCell(c)
				} else {
					cells[i] = ocrCell(c)
				}
			}
			fmt.Fprintf(&b, "L%d: %s\n", r.Row, strings.Join(cells, " | "))
		}
	}
	if t.Source == TableSheet {
		if data == 0 {
			b.WriteString("(no visible cells)\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

var (
	reTablePage = regexp.MustCompile(`(?m)^=== FILE (\d+) PAGE (\d+) ===$`)
	reTableAny  = regexp.MustCompile(`(?m)^=== FILE \d+ (?:PAGE|SHEET) \d+ ===$`)
	reTableLine = regexp.MustCompile(`^L(\d{1,6}): (.*)$`)
)

// BuildTables reads the typed tables of an upload from its authenticated
// parsed bytes: each visible sheet's cells, and each OCR page whose columns the
// producer validated. It returns nil, with a fixed status, when the set is too
// large or unreadable; the source then keeps its legacy text.
func BuildTables(ctx context.Context, files []File, prepared media.Prepared) ([]TableFact, string) {
	var out []TableFact
	rows, cells := 0, 0
	over := func(r, c int) bool {
		rows, cells = rows+r, cells+c
		return rows > MaxTableRows || cells > MaxTableCells
	}
	pageText := ocrPageText(prepared.Text)
	for fi, f := range files {
		file := fi + 1
		if isSheet(f.Info) {
			sheets, err := bom.ReadSheets(ctx, bytes.NewReader(f.Data))
			if err != nil {
				return nil, "unreadable"
			}
			for si, s := range sheets {
				t := TableFact{File: file, Part: si + 1, Source: TableSheet}
				if s.Title != "" {
					t.Rows = append(t.Rows, RowFact{Kind: RowTitle, Text: s.Title})
				}
				if len(s.Rows) > 0 {
					names := make([]string, len(s.Columns))
					for i, c := range s.Columns {
						n, err := excelize.ColumnNumberToName(c)
						if err != nil || len(names) > MaxTableCols {
							return nil, "unreadable"
						}
						names[i] = n
					}
					t.Rows = append(t.Rows, RowFact{Kind: RowColumns, Text: strings.Join(names, " | ")})
					for _, m := range s.Merges {
						a, e1 := excelize.CoordinatesToCellName(m.FirstCol, m.FirstRow)
						z, e2 := excelize.CoordinatesToCellName(m.LastCol, m.LastRow)
						if e1 == nil && e2 == nil {
							t.Rows = append(t.Rows, RowFact{Kind: RowMerge, Text: a + ":" + z})
						}
					}
					if len(s.RowNumbers) < len(s.Rows) {
						return nil, "unreadable"
					}
					for i, row := range s.Rows {
						if over(1, len(row)) {
							return nil, "too_large"
						}
						t.Rows = append(t.Rows, RowFact{Row: s.RowNumbers[i], Cells: append([]string(nil), row...)})
					}
				}
				out = append(out, t)
			}
			continue
		}
		units, ok := ocrUnits(file, pageText[file], prepared.Tables)
		if !ok {
			return nil, "unreadable"
		}
		for _, u := range units {
			r, c := 0, 0
			for _, row := range u.Rows {
				r++
				c += len(row.Cells)
			}
			if over(r, c) {
				return nil, "too_large"
			}
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return nil, ""
	}
	if ValidateTables(out) != nil {
		return nil, "too_large"
	}
	return out, ""
}

type pageBody struct {
	page  int
	lines map[int]string
	order []int
	raw   string // the segment exactly as the legacy text has it
}

// ocrPageText cuts the prepared text into OCR page segments by file. The text
// is server-made; a spreadsheet cell can never start a line with a marker.
func ocrPageText(text string) map[int][]pageBody {
	out := map[int][]pageBody{}
	locs := reTableAny.FindAllStringIndex(text, -1)
	for k, l := range locs {
		end := len(text)
		if k+1 < len(locs) {
			end = locs[k+1][0]
		}
		head := text[l[0]:l[1]]
		m := reTablePage.FindStringSubmatch(head)
		if m == nil {
			continue
		}
		file, _ := strconv.Atoi(m[1])
		page, _ := strconv.Atoi(m[2])
		pb := pageBody{page: page, lines: map[int]string{}, raw: text[l[0]:end]}
		for _, ln := range strings.Split(strings.TrimRight(text[l[1]:end], "\n"), "\n") {
			if mm := reTableLine.FindStringSubmatch(ln); mm != nil {
				n, _ := strconv.Atoi(mm[1])
				pb.lines[n] = mm[2]
				pb.order = append(pb.order, n)
			}
		}
		out[file] = append(out[file], pb)
	}
	return out
}

func fallbackUnit(file int, pages []pageBody, reasons []string) TableFact {
	var b strings.Builder
	for _, p := range pages {
		b.WriteString(p.raw)
	}
	return TableFact{File: file, Part: 1, Source: TableOCR, Reason: dedupe(append([]string{"legacy_fallback"}, reasons...)),
		Rows: []RowFact{{Kind: RowRaw, Text: b.String()}}}
}

// flattenNote writes the cells of a printed line that sits above a table as one
// line of text: blank cells are dropped and the rest are joined with "; ".
func flattenNote(line string) string {
	var parts []string
	for _, c := range strings.Split(line, " | ") {
		if c = strings.TrimSpace(c); c != "" && c != "(blank)" {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, "; ")
}

func dedupe(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if tableReasons[s] && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ocrUnits builds the units of one OCR file. The file is typed only when every
// page is a validated, fully covered table page or has no table-like line at
// all; anything else (an unanchored or partial table, an uncovered line that
// is itself a table row) keeps the whole file as its legacy text, so a line the
// structure does not cover is never dropped and never read as covered.
func ocrUnits(file int, pages []pageBody, tables []media.TableProv) ([]TableFact, bool) {
	if len(pages) == 0 {
		return nil, true
	}
	var units []TableFact
	var headers []string
	var reasons []string
	for _, pg := range pages {
		var tp *media.TableProv
		for i := range tables {
			if tables[i].File == file && tables[i].Page == pg.page {
				tp = &tables[i]
			}
		}
		u := TableFact{File: file, Part: pg.page, Source: TableOCR}
		if tp == nil {
			for _, n := range pg.order {
				if strings.Contains(pg.lines[n], " | ") {
					return []TableFact{fallbackUnit(file, pages, nil)}, true
				}
				u.Rows = append(u.Rows, RowFact{Row: n, Kind: RowText, Text: pg.lines[n]})
			}
			units = append(units, u)
			continue
		}
		reasons = append(reasons, tp.Reason...)
		if tp.Unanchored || tp.Partial || len(tp.Lines) == 0 || tp.Rows != len(pg.order) {
			return []TableFact{fallbackUnit(file, pages, reasons)}, true
		}
		if tp.Continued {
			if len(headers) != len(tp.Bands) {
				return []TableFact{fallbackUnit(file, pages, reasons)}, true
			}
			u.Rows = append(u.Rows, RowFact{Kind: RowCarry, Cells: append([]string(nil), headers...)})
		}
		byLine := map[int][]media.TCell{}
		for _, l := range tp.Lines {
			if len(l) > 0 {
				byLine[l[0].Line] = l
			}
		}
		first := true
		firstLine := 0
		for n := range byLine {
			if firstLine == 0 || n < firstLine {
				firstLine = n
			}
		}
		for _, n := range pg.order {
			l, structured := byLine[n]
			if !structured {
				if n < firstLine && strings.Contains(pg.lines[n], " | ") {
					// A block of cells above the table's header (a ship-to
					// line, a family and a code) is a note, not a row of it.
					u.Rows = append(u.Rows, RowFact{Row: n, Kind: RowText, Text: flattenNote(pg.lines[n])})
					continue
				}
				if strings.Contains(pg.lines[n], " | ") {
					return []TableFact{fallbackUnit(file, pages, reasons)}, true
				}
				u.Rows = append(u.Rows, RowFact{Row: n, Kind: RowText, Text: pg.lines[n]})
				continue
			}
			cells := make([]string, len(tp.Bands))
			var span []int
			for _, c := range l {
				if c.Band < 0 || c.Band >= len(cells) || c.Span < 0 || c.Band+c.Span >= len(cells) {
					return []TableFact{fallbackUnit(file, pages, reasons)}, true
				}
				if c.Span > 0 {
					if cells[c.Band] != "" {
						return []TableFact{fallbackUnit(file, pages, reasons)}, true
					}
					if span == nil {
						span = make([]int, len(cells))
					}
					span[c.Band] = c.Span
				}
				if cells[c.Band] != "" {
					cells[c.Band] += " "
				}
				cells[c.Band] += c.Text
			}
			for i, n := range span {
				for j := i + 1; j <= i+n; j++ {
					if cells[j] != "" {
						return []TableFact{fallbackUnit(file, pages, reasons)}, true
					}
				}
			}
			if span != nil {
				u.Reason = dedupe(append(u.Reason, "ambiguous_party_region"))
			}
			u.Rows = append(u.Rows, RowFact{Row: n, Cells: cells, Span: span})
			if first && !tp.Continued {
				first = false
				headers = make([]string, len(tp.Bands))
				for i, b := range tp.Bands {
					headers[i] = strings.Join(b.HeaderWords, " ")
				}
			}
		}
		units = append(units, u)
	}
	return units, true
}
