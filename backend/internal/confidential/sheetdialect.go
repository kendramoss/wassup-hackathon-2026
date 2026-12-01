package confidential

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The spreadsheet dialect is written by extract.prepareSheets:
//
//	=== FILE n SHEET m ===
//	SHEET TITLE: <cell>
//	COLUMNS: A | C | D
//	MERGE: A1:C1
//	L<row>: <cell> | <cell>
//
// A cell is plain text or a Go quoted string. Its structure is read from the
// SOURCE text, before any normalisation, by a bounded decoder that never
// executes anything: a quoted cell can hold a pipe, a quote, a backslash, an
// escaped newline or a fake marker and still cannot start a line, add a column
// or close its own quotes. Every decoded cell is then normalised ON ITS OWN, so
// no escape or compatibility character it holds can build structure.
var (
	reSheetWrapper = regexp.MustCompile(`^=== FILE \d{1,3} SHEET \d{1,3} ===$`)
	reSheetAnchor  = regexp.MustCompile(`(?m)^=== FILE \d{1,3} SHEET \d{1,3} ===$`)
	reSheetRow     = regexp.MustCompile(`^L(\d{1,8}): `)
	reMergeRange   = regexp.MustCompile(`^([A-Z]{1,3})(\d{1,8}):([A-Z]{1,3})(\d{1,8})$`)
)

type sheetKind int

const (
	sheetWrapper sheetKind = iota
	sheetTitle
	sheetColumns
	sheetMerge
	sheetRowKind
)

// sheetLine is one structural line of a spreadsheet block. cells are byte
// ranges of the normalised text, content only (no quote marks).
type sheetLine struct {
	kind  sheetKind
	row   int
	cells []atomSpan
}

type viewBuilder struct {
	b     strings.Builder
	st    []int
	en    []int
	fixed []atomSpan
}

func (v *viewBuilder) mark(s, e int) {
	if s < e {
		v.fixed = append(v.fixed, atomSpan{s, e})
	}
}

// identity appends src as is; each byte maps to itself at off. structural bytes
// are never redacted.
func (v *viewBuilder) identity(src string, off int, structural bool) {
	v.b.WriteString(src)
	for i := 0; i < len(src); i++ {
		v.st = append(v.st, off+i)
		v.en = append(v.en, off+i+1)
	}
	if structural {
		v.mark(off, off+len(src))
	}
}

func (v *viewBuilder) legacy(chunk string, off int) {
	n := normalize(chunk)
	v.b.WriteString(n.text)
	for i := range n.start {
		v.st = append(v.st, n.start[i]+off)
		v.en = append(v.en, n.end[i]+off)
	}
}

// normalizeSource is normalize for text that may hold spreadsheet blocks. Text
// with no block is normalised exactly as before. Otherwise lines that are not
// part of a block keep the legacy normalisation and block lines are parsed by
// their source structure.
func normalizeSource(src string) normText {
	if !reSheetAnchor.MatchString(src) {
		return normalize(src)
	}
	var v viewBuilder
	var lines []sheetLine
	var area []atomSpan
	inSheet := false
	chunk := 0
	areaStart := 0
	closeArea := func() {
		if v.b.Len() > areaStart {
			area = append(area, atomSpan{areaStart, v.b.Len()})
		}
	}
	for pos := 0; pos < len(src); {
		end := strings.IndexByte(src[pos:], '\n')
		next := len(src)
		body := src[pos:]
		if end >= 0 {
			next, body = pos+end+1, src[pos:pos+end]
		}
		term := src[pos+len(body) : next]
		if !inSheet {
			if reSheetWrapper.MatchString(body) {
				v.legacy(src[chunk:pos], chunk)
				areaStart = v.b.Len()
				inSheet = true
				lines = append(lines, sheetLine{kind: sheetWrapper})
				v.identity(body, pos, true)
				v.identity(term, pos+len(body), true)
			}
			pos = next
			continue
		}
		kind, prefix, rowNo := sheetLineKind(body)
		switch {
		case kind < 0:
			closeArea()
			inSheet = false
			chunk = pos
			continue
		case kind == int(sheetWrapper):
			lines = append(lines, sheetLine{kind: sheetWrapper})
			v.identity(body, pos, true)
		case body == "" || body == "(no visible cells)":
			v.identity(body, pos, false)
		default:
			v.identity(body[:prefix], pos, true)
			ln := sheetLine{kind: sheetKind(kind), row: rowNo}
			if sheetKind(kind) == sheetTitle {
				ln.cells = []atomSpan{v.cell(body, prefix, len(body), pos)}
			} else {
				ln.cells = v.cells(body, prefix, pos)
			}
			lines = append(lines, ln)
		}
		v.identity(term, pos+len(body), true)
		pos = next
	}
	if inSheet {
		closeArea()
	} else {
		v.legacy(src[chunk:], chunk)
	}
	return normText{text: v.b.String(), start: v.st, end: v.en, fixed: v.fixed, sheet: lines, sheetArea: area}
}

// sheetLineKind classifies one line inside a block. -1 means the block ended.
func sheetLineKind(body string) (kind, prefix, row int) {
	switch {
	case reSheetWrapper.MatchString(body):
		return int(sheetWrapper), 0, 0
	case body == "" || body == "(no visible cells)":
		return int(sheetRowKind), 0, 0
	case strings.HasPrefix(body, "SHEET TITLE: "):
		return int(sheetTitle), len("SHEET TITLE: "), 0
	case strings.HasPrefix(body, "COLUMNS: "):
		return int(sheetColumns), len("COLUMNS: "), 0
	case strings.HasPrefix(body, "MERGE: "):
		return int(sheetMerge), len("MERGE: "), 0
	}
	if m := reSheetRow.FindStringSubmatch(body); m != nil {
		n, _ := strconv.Atoi(m[1])
		return int(sheetRowKind), len(m[0]), n
	}
	return -1, 0, 0
}

// cells parses body[from:] as cells separated by " | " and appends them.
func (v *viewBuilder) cells(body string, from, off int) []atomSpan {
	var out []atomSpan
	i := from
	for {
		stop := len(body)
		if body[i:] != "" && body[i] == '"' {
			if j := closeQuote(body, i+1); j >= 0 && (j+1 == len(body) || strings.HasPrefix(body[j+1:], " | ")) {
				stop = j + 1
			} else if k := strings.Index(body[i:], " | "); k >= 0 {
				stop = i + k
			}
		} else if k := strings.Index(body[i:], " | "); k >= 0 {
			stop = i + k
		}
		out = append(out, v.cell(body, i, stop, off))
		if stop >= len(body) {
			return out
		}
		v.identity(" | ", off+stop, true)
		i = stop + 3
	}
}

// cell decodes body[a:b] (a quoted string when it is well formed), normalises
// the value alone and appends it.
func (v *viewBuilder) cell(body string, a, b, off int) atomSpan {
	raw := body[a:b]
	startView := v.b.Len()
	var dec []byte
	var ds, de []int
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' && closeQuote(raw, 1) == len(raw)-1 {
		v.mark(off+a, off+a+1)
		v.mark(off+b-1, off+b)
		dec, ds, de = decodeQuoted(raw[1:len(raw)-1], off+a+1)
	} else {
		dec = []byte(raw)
		ds, de = make([]int, len(raw)), make([]int, len(raw))
		for k := range raw {
			ds[k], de[k] = off+a+k, off+a+k+1
		}
	}
	n := normalize(string(dec))
	v.b.WriteString(n.text)
	for k := range n.start {
		v.st = append(v.st, ds[n.start[k]])
		v.en = append(v.en, de[n.end[k]-1])
	}
	return atomSpan{startView, v.b.Len()}
}

// closeQuote returns the index of the quote that ends a string whose content
// starts at from, honouring backslash escapes, or -1.
func closeQuote(s string, from int) int {
	for i := from; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

// decodeQuoted decodes the escapes of a Go quoted string body into bytes. For
// every output byte it records the source range of the escape or byte it came
// from. A malformed escape stays literal. It allocates in proportion to the
// input and runs nothing.
func decodeQuoted(raw string, off int) (out []byte, ds, de []int) {
	put := func(b []byte, s, e int) {
		for _, c := range b {
			out = append(out, c)
			ds = append(ds, off+s)
			de = append(de, off+e)
		}
	}
	for k := 0; k < len(raw); {
		c := raw[k]
		if c != '\\' || k+1 >= len(raw) {
			put([]byte{c}, k, k+1)
			k++
			continue
		}
		switch e := raw[k+1]; e {
		case 'a', 'b', 'f', 'n', 'r', 't', 'v':
			put([]byte{map[byte]byte{'a': 7, 'b': 8, 'f': 12, 'n': 10, 'r': 13, 't': 9, 'v': 11}[e]}, k, k+2)
			k += 2
		case '\\', '"', '\'':
			put([]byte{e}, k, k+2)
			k += 2
		case 'x', 'u', 'U':
			width := map[byte]int{'x': 2, 'u': 4, 'U': 8}[e]
			if k+2+width <= len(raw) {
				if v, err := strconv.ParseUint(raw[k+2:k+2+width], 16, 32); err == nil {
					if e == 'x' {
						put([]byte{byte(v)}, k, k+2+width)
						k += 2 + width
						continue
					}
					if r := rune(v); utf8.ValidRune(r) {
						put([]byte(string(r)), k, k+2+width)
						k += 2 + width
						continue
					}
				}
			}
			put([]byte{c}, k, k+1)
			k++
		case '0', '1', '2', '3', '4', '5', '6', '7':
			if k+4 <= len(raw) {
				if v, err := strconv.ParseUint(raw[k+1:k+4], 8, 16); err == nil && v < 256 {
					put([]byte{byte(v)}, k, k+4)
					k += 4
					continue
				}
			}
			put([]byte{c}, k, k+1)
			k++
		default:
			put([]byte{c}, k, k+1)
			k++
		}
	}
	return
}

// subtractFixed returns [a,b) with the structural ranges removed.
func subtractFixed(a, b int, fixed []atomSpan) []atomSpan {
	pieces := []atomSpan{{a, b}}
	for _, f := range fixed {
		if f.e <= a || f.s >= b {
			continue
		}
		var next []atomSpan
		for _, p := range pieces {
			if f.e <= p.s || f.s >= p.e {
				next = append(next, p)
				continue
			}
			if p.s < f.s {
				next = append(next, atomSpan{p.s, f.s})
			}
			if f.e < p.e {
				next = append(next, atomSpan{f.e, p.e})
			}
		}
		pieces = next
	}
	return pieces
}

// maskSheets returns t with spreadsheet blocks blanked (newlines kept), so the
// page-layout role parser never reads a spreadsheet row.
func maskSheets(t string, area []atomSpan) string {
	if len(area) == 0 {
		return t
	}
	b := []byte(t)
	for _, a := range area {
		for i := a.s; i < a.e && i < len(b); i++ {
			if b[i] != '\n' {
				b[i] = ' '
			}
		}
	}
	return string(b)
}

func columnNumber(letters string) int {
	n := 0
	for _, r := range letters {
		n = n*26 + int(r-'A') + 1
	}
	return n
}

type mergeBox struct{ r1, c1, r2, c2 int }

// mergeRole adds one protected column. A column is never released; when two
// headers disagree about its class the company reading wins, because it also
// covers values with digits.
func mergeRole(protected map[int]Class, col int, c Class) {
	if old, ok := protected[col]; ok && (old == ClassCompany || c != ClassCompany) {
		return
	}
	protected[col] = c
}

// sheetRoles assigns party roles to the cells of spreadsheet rows from the
// parsed structure. Protection is accumulated, never released: every row that
// names a party role and reads as column labels adds its party columns to the
// ones already protected in the sheet, whatever else the row holds and however
// many ordinary labels it has. Nothing but a sheet boundary removes a column,
// so an ambiguous row (a restated header, a header-like data row, a row of
// label words) can only widen the protection. In such a candidate row the
// exact label words (party labels and ordinary column labels) are not
// tokenized, so a restated header stays readable; any other cell, including
// a private value that merely equals a label word in a row with no party word,
// is. A header cell left blank by a merge inherits the party role of the
// merged range it sits in. Strong spans from other detectors always apply.
func sheetRoles(n normText, inv *Inventory, taint *tableTaint) []nspan {
	if len(n.sheet) == 0 {
		return nil
	}
	t := n.text
	var out []nspan
	if taint != nil {
		out = append(out, sheetTaintSpans(n, inv, taint)...)
	}
	protected := map[int]Class{}
	var cols []int
	var merges []mergeBox
	for _, ln := range n.sheet {
		switch ln.kind {
		case sheetWrapper:
			protected, cols, merges = map[int]Class{}, nil, nil
			continue
		case sheetColumns:
			cols = cols[:0]
			for _, c := range ln.cells {
				cols = append(cols, columnNumber(t[c.s:c.e]))
			}
			continue
		case sheetMerge:
			for _, c := range ln.cells {
				if m := reMergeRange.FindStringSubmatch(t[c.s:c.e]); m != nil {
					r1, _ := strconv.Atoi(m[2])
					r2, _ := strconv.Atoi(m[4])
					merges = append(merges, mergeBox{r1, columnNumber(m[1]), r2, columnNumber(m[3])})
				}
			}
			continue
		case sheetTitle:
			continue
		}
		if len(ln.cells) < 2 {
			continue
		}
		header, allLabels := map[int]Class{}, true
		for i, c := range ln.cells {
			label := t[c.s:c.e]
			if cl, ok := tablePartyRole(label); ok {
				header[i] = cl
			}
			if !headerCell(label) {
				allLabels = false
			}
		}
		// A party label cell alone adds its column to the protected set;
		// neighbouring cells (No., Rev., long or numeric headings) are no
		// evidence for or against it. Ordinary label words are exempt from
		// tokenization only in a row that reads as labels throughout.
		candidate := len(header) > 0
		if candidate {
			for i, c := range ln.cells {
				if _, ok := header[i]; ok || t[c.s:c.e] != "(blank)" {
					continue
				}
				if cl, ok := mergedRole(header, cols, merges, ln.row, i); ok {
					header[i] = cl
				}
			}
			for col, cl := range header {
				mergeRole(protected, col, cl)
			}
		}
		for col, cell := range ln.cells {
			c, ok := protected[col]
			if !ok {
				continue
			}
			raw := t[cell.s:cell.e]
			if candidate {
				if _, party := tablePartyRole(raw); party || allLabels && columnLabel(raw) {
					continue
				}
			}
			if v, ok := roleCellValue(raw, c); ok {
				off := cell.s + strings.Index(raw, v)
				out = append(out, nspan{s: off, e: off + len(v), class: c, strong: true})
			}
		}
	}
	return out
}

// mergedRole returns the party role of the header cell at the top-left of a
// merged range that covers column index i of row.
func mergedRole(header map[int]Class, cols []int, merges []mergeBox, row, i int) (Class, bool) {
	if i >= len(cols) {
		return "", false
	}
	for _, m := range merges {
		if row < m.r1 || row > m.r2 || cols[i] < m.c1 || cols[i] > m.c2 {
			continue
		}
		for j, c := range cols {
			if c == m.c1 {
				if cl, ok := header[j]; ok {
					return cl, true
				}
			}
		}
	}
	return "", false
}

// sheetBlocks splits the structural lines of a normalised text into the
// spreadsheet blocks the wrapper lines delimit.
func sheetBlocks(n normText) [][]sheetLine {
	var out [][]sheetLine
	var cur []sheetLine
	for _, ln := range n.sheet {
		if ln.kind == sheetWrapper {
			if len(cur) > 0 {
				out = append(out, cur)
			}
			cur = nil
			continue
		}
		cur = append(cur, ln)
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// sheetSig reads one sheet block by structure and cells (the registry form;
// see typedSig).
func sheetSig(t string, block []sheetLine) *typedSig {
	var heads []string
	var cells [][]string
	for _, ln := range block {
		var row []string
		for _, c := range ln.cells {
			row = append(row, keyForm(t[c.s:c.e]))
		}
		heads = append(heads, strconv.Itoa(int(ln.kind))+"#"+strconv.Itoa(ln.row))
		cells = append(cells, row)
	}
	return newSig(heads, cells)
}

func sheetBlockHasStem(t string, block []sheetLine) bool {
	for _, ln := range block {
		if ln.kind != sheetRowKind && ln.kind != sheetTitle {
			continue
		}
		for _, c := range ln.cells {
			if stemCell(t[c.s:c.e]) {
				return true
			}
		}
	}
	return false
}

// sheetTaintSpans is the table-region taint for spreadsheet blocks: a block
// (all its rows and its title) with a party word anywhere in it is tainted
// unless this process rendered it from typed tables.
func sheetTaintSpans(n normText, inv *Inventory, taint *tableTaint) []nspan {
	var out []nspan
	for _, block := range sheetBlocks(n) {
		if !sheetBlockHasStem(n.text, block) || typedRegions.has(sheetSig(n.text, block)) {
			continue
		}
		for _, ln := range block {
			if ln.kind == sheetRowKind || ln.kind == sheetTitle {
				out = append(out, taintSpans(n.text, ln.cells, 0, inv, taint)...)
			}
		}
	}
	return out
}
