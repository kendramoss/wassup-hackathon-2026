package media

import (
	"fmt"
	"sort"
)

// Table provenance keeps what layout() flattens: which words, at which
// boxes, sat in which printed line and candidate column band. It is a
// server-internal value. Nothing reads it yet, it has no JSON form and its
// formatting methods print counts only, so it cannot reach an error, a log
// line or a response by accident.
//
// A column band is only reported as anchored when its left edge is the left
// edge of a header cell AND data rows repeat that left edge (positive
// evidence) AND no data word crosses it. Anything less is reported as
// Unanchored or Fused with a fixed reason; cells are then not split at all.

const (
	maxProvRows   = 200   // retained lines per table
	maxProvTables = 64    // tables per Prepare call
	maxProvWords  = 20000 // retained word boxes per Prepare call
	minTableCells = 3     // header row: cells separated by a wide gap
)

// Fixed, value-free reasons.
const (
	reasonFused        = "fused_band"
	reasonInsufficient = "insufficient_rows"
	reasonGeometry     = "unanchored_geometry"
	reasonContinuation = "unanchored_continuation"
	reasonTooManyBands = "too_many_bands"
	reasonTruncated    = "truncated"
	reasonSkipped      = "skipped_rows"
)

// WordBox is one original OCR word.
type WordBox struct {
	X0, Y0, X1, Y1 int
	Conf           float64
	Text           string
	Unclear        bool
}

// Band is one candidate column. AX is the validated anchor (a header cell's
// left edge); Anchor is false for candidates that were not validated.
type Band struct {
	X0, X1      int
	AX          int
	Anchor      bool
	HeaderWords []string
}

// TCell is the words of one printed line that fall in one band.
type TCell struct {
	Band, Line int // Line is the 1-based printed line number used by Prepared.Text
	// Span is how many bands to the right of Band the cell reaches. Zero for an
	// ordinary cell. A wide cell is one printed run of words that crosses a
	// column boundary; it holds the whole run and no other cell is in the
	// bands it reaches.
	Span    int
	X0, X1  int
	Text    string // unclear words read "[unclear]", as in Prepared.Text
	Unclear bool
	Boxes   []WordBox
}

// TableProv is the provenance of one table on one page of one file.
type TableProv struct {
	File, Page int
	Bands      []Band
	Lines      [][]TCell // empty unless the bands are anchored
	Fused      []int     // bands whose anchor a word crosses, or whose multi-word header has no anchor
	Unanchored bool
	Continued  bool // bands inherited from an earlier page of the same file
	Tol        int  // alignment tolerance in pixels used for this table
	Reason     []string
	// Rows is how many printed lines the page has (the highest L number of its
	// Text). Lines holds only the structured ones: every other line of the
	// page, a wrapped one-cell row inside the table, a row after it or one the
	// budget cut, is plain text and must be read from Prepared.Text.
	Rows int
	// Partial is true when some table-like line of the page is not in Lines
	// (reasons skipped_rows or truncated). Unanchored tables hold no Lines at
	// all, so for them every line is uncovered.
	Partial bool
}

// Covered reports whether printed line n (1-based, as in Text) is a structured
// line of this table.
func (t TableProv) Covered(n int) bool {
	for _, l := range t.Lines {
		if len(l) > 0 && l[0].Line == n {
			return true
		}
	}
	return false
}

func (b Band) String() string   { return fmt.Sprintf("band[%d,%d anchor=%v]", b.X0, b.X1, b.Anchor) }
func (b Band) GoString() string { return b.String() }
func (c TCell) String() string {
	return fmt.Sprintf("cell[band=%d line=%d words=%d]", c.Band, c.Line, len(c.Boxes))
}
func (c TCell) GoString() string   { return c.String() }
func (w WordBox) String() string   { return "word[redacted]" }
func (w WordBox) GoString() string { return w.String() }
func (t TableProv) String() string {
	return fmt.Sprintf("table[file=%d page=%d bands=%d lines=%d unanchored=%v reason=%v]", t.File, t.Page, len(t.Bands), len(t.Lines), t.Unanchored, t.Reason)
}
func (t TableProv) GoString() string { return t.String() }

// provBudget bounds everything one Prepare call may retain.
type provBudget struct{ bytes, words, tables int }

func newProvBudget(bytes int) *provBudget {
	return &provBudget{bytes: bytes, words: maxProvWords, tables: maxProvTables}
}

// tablesOf returns the table of one page: none when no row looks like a
// table, otherwise exactly one TableProv. prior is the last anchored table
// of the SAME file; geometry is never inherited from another file.
func tablesOf(rows []row, file, page int, prior *TableProv, b *provBudget) []TableProv {
	out := tablesOfRows(rows, file, page, prior, b)
	for i := range out {
		out[i].Rows = len(rows)
		if out[i].Unanchored {
			continue
		}
		covered := map[int]bool{}
		for _, l := range out[i].Lines {
			if len(l) > 0 {
				covered[l[0].Line] = true
			}
		}
		// Only lines from the first structured one on can be skipped table
		// rows; a two-cell line above the header is a title or a note.
		skipped, started := false, false
		for r := range rows {
			if covered[r+1] {
				started = true
			} else if started && len(splitCells(rows[r])) >= 2 {
				skipped = true
			}
		}
		if skipped {
			out[i].Reason = append(out[i].Reason, reasonSkipped)
		}
		for _, r := range out[i].Reason {
			if r == reasonSkipped || r == reasonTruncated {
				out[i].Partial = true
			}
		}
	}
	return out
}

func tablesOfRows(rows []row, file, page int, prior *TableProv, b *provBudget) []TableProv {
	ncell := make([]int, len(rows))
	var hs []int
	for i, r := range rows {
		ncell[i] = len(splitCells(r))
		for _, w := range r.words {
			hs = append(hs, w.h)
		}
	}
	med := median(hs)
	tol := max(1, int(0.5*med))
	gapMin := int(0.75 * med)
	mkTP := func() TableProv { return TableProv{File: file, Page: page, Tol: tol} }

	if b.tables <= 0 {
		t := mkTP()
		t.Unanchored, t.Reason = true, []string{reasonTruncated}
		return []TableProv{t}
	}

	// Continuation: the page repeats the geometry of an earlier anchored
	// page of the same file, shown by its own rows.
	var tableRows []int
	var priorAnchors []int
	if prior != nil {
		for _, bd := range prior.Bands {
			priorAnchors = append(priorAnchors, bd.AX)
		}
	}
	for i := range rows {
		if ncell[i] >= 2 || ncell[i] == 1 && len(priorAnchors) > 0 && onAnchors(rows[i], priorAnchors, tol) {
			tableRows = append(tableRows, i)
		}
	}
	contTried := false
	if prior != nil && prior.File == file && !prior.Unanchored && len(prior.Bands) > 0 && len(tableRows) > 0 {
		contTried = true
		anchors := make([]int, len(prior.Bands))
		for i, bd := range prior.Bands {
			anchors[i] = bd.AX
		}
		ev := validate(rows, tableRows, anchors, tol, gapMin)
		if len(ev.crossing) == 0 && ev.ok(len(tableRows)) {
			t := mkTP()
			t.Continued = true
			t.Bands = append([]Band(nil), prior.Bands...)
			for i := range t.Bands {
				t.Bands[i].HeaderWords = nil
			}
			fill(&t, rows, tableRows, anchors, b)
			b.tables--
			return []TableProv{t}
		}
	}

	// A page that fails to repeat earlier geometry is not re-read as a new
	// table: its first row cannot be told from a header without trusting its
	// text, so it stays explicitly unanchored.
	if contTried {
		t := mkTP()
		t.Unanchored, t.Reason = true, []string{reasonContinuation}
		b.tables--
		return []TableProv{t}
	}

	// The header is the candidate row whose table covers the most rows: the
	// first row with three cells can be a note block above the table (a
	// shipper, a family and a code in one line), not the column header.
	var cands []int
	for i := range rows {
		if ncell[i] >= minTableCells {
			cands = append(cands, i)
			if len(cands) == maxHeaderCandidates {
				break
			}
		}
	}
	if len(cands) == 0 {
		return nil
	}
	// A later row is the header only when its table covers more rows than any
	// table read from an earlier row: a table that fails to anchor never gives
	// way to one of its own rows used as a header.
	var best *TableProv
	var bestFill func()
	bestEnd, seen := 0, 0
	for ci, hdr := range cands {
		t, data, fillIt := tryHeader(rows, ncell, hdr, tol, gapMin, mkTP(), b)
		switch {
		case ci == 0:
			best, bestFill, bestEnd = t, fillIt, hdr+len(data)
		case t.Unanchored:
		case best.Unanchored && len(data) > seen:
			best, bestFill, bestEnd = t, fillIt, hdr+len(data)
		case !best.Unanchored && hdr+len(data) == bestEnd && len(t.Bands) > len(best.Bands):
			// The same rows split into more columns: the earlier row was a
			// block of notes whose cells line up with some of them.
			best, bestFill = t, fillIt
		}
		seen = max(seen, len(data))
	}
	if bestFill != nil {
		bestFill()
	}
	b.tables--
	return []TableProv{*best}
}

const maxHeaderCandidates = 6

// tryHeader builds the table for one candidate header row. fillIt cuts the
// cells and spends the budget; it is nil when the table is unanchored.
func tryHeader(rows []row, ncell []int, hdr, tol, gapMin int, t0 TableProv, b *provBudget) (*TableProv, []int, func()) {
	t := &t0
	hcells := splitCells(rows[hdr])
	for wi, w := range rows[hdr].words {
		if wi >= maxColumns || len(hcells) >= maxColumns {
			break
		}
		if wi == 0 || !startsAt(rows[hdr].words, wi, w.left, tol, gapMin) {
			continue
		}
		inside := -1
		for k, c := range hcells {
			if w.left > c.x0+tol && w.left < c.x1 {
				inside = k
				break
			}
		}
		if inside < 0 {
			continue
		}
		hits := 0
		for ri := hdr + 1; ri < len(rows) && ri <= hdr+maxProvRows; ri++ {
			for j := range rows[ri].words {
				if startsAt(rows[ri].words, j, w.left, tol, gapMin) {
					hits++
					break
				}
			}
			if hits >= 2 {
				break
			}
		}
		if hits < 2 {
			continue
		}
		left, right := hcells[inside], hcells[inside]
		left.x1, right.x0 = rows[hdr].words[wi-1].left+rows[hdr].words[wi-1].w, w.left
		hcells = append(hcells[:inside], append([]cellText{left, right}, hcells[inside+1:]...)...)
	}
	if len(hcells) > maxColumns {
		t.Unanchored, t.Reason = true, []string{reasonTooManyBands}
		return t, nil, nil
	}
	anchors := make([]int, len(hcells))
	hwords := headerWords(rows[hdr], hcells)
	for i, c := range hcells {
		anchors[i] = c.x0
	}
	var data []int
	for i := hdr + 1; i < len(rows); i++ {
		if ncell[i] >= 2 || ncell[i] == 1 && onAnchors(rows[i], anchors, tol) {
			data = append(data, i)
			continue
		}
		break
	}
	t.Bands = candidateBands(rows, hdr, data, anchors, tol)
	for i := range t.Bands {
		t.Bands[i].HeaderWords = hwords[i]
	}
	ev := validate(rows, data, anchors, tol, gapMin)
	switch {
	case len(ev.crossing) > 0:
		t.Unanchored, t.Fused, t.Reason = true, ev.crossing, []string{reasonFused}
	case len(data) < 2:
		t.Unanchored, t.Reason = true, []string{reasonInsufficient}
	case !ev.ok(len(data)):
		t.Unanchored, t.Reason = true, []string{reasonGeometry}
		for k, h := range hwords {
			if len(h) > 1 && ev.hits[k] < need(len(data)) {
				t.Fused = append(t.Fused, k)
			}
		}
		if len(t.Fused) > 0 {
			t.Reason = append(t.Reason, reasonFused)
		}
	default:
		for i := range t.Bands {
			t.Bands[i].Anchor = true
		}
		return t, data, func() { fill(t, rows, append([]int{hdr}, data...), anchors, b) }
	}
	return t, data, nil
}

// onAnchors reports whether a one-cell row starts at a column anchor after the
// first: a wrapped line of a table cell, as opposed to a note, a footer or a
// page number, which start at the left edge of the first column.
func onAnchors(r row, anchors []int, tol int) bool {
	if len(r.words) == 0 || len(anchors) < 2 {
		return false
	}
	left := r.words[0].left
	for _, a := range anchors[1:] {
		if abs(left-a) <= tol {
			return true
		}
	}
	return false
}

func need(n int) int { return max(2, (n+1)/2) }

type evidence struct {
	hits     []int // data rows that show a word starting at each anchor
	crossing []int // anchors a data word crosses
	occupied []int // data rows with any word in each band
	ragged   []int // data rows whose first word in a band does not start at its anchor
}

// ok reports whether every band is shown by the data. A band most rows fill
// at its anchor is shown. A sparse band (a cell most rows leave empty, such as
// a quantity on a step row) is shown when it is empty in every row, or when
// every row that has text in it starts that text at the anchor.
// Text that starts anywhere else in a band is a guess, so it never shows it.
func (e evidence) ok(n int) bool {
	if n < 2 {
		return false
	}
	for k, h := range e.hits {
		if h >= need(n) {
			continue
		}
		if k < len(e.occupied) && e.ragged[k] == 0 {
			continue
		}
		return false
	}
	return true
}

// validate scans each listed row once. For every anchor it counts rows with a
// word starting within tol of it (gap-preceded unless it is the first word)
// and records any word that straddles it. A straddling word is not by itself a
// reason to refuse the page: its printed run is one wide cell (see crossRuns)
// when nothing else is in the bands the run reaches and the page does not
// cross often. Only a straddle that cannot be placed that way is reported in
// crossing. Linear in words x anchors (<=16).
func validate(rows []row, idx []int, anchors []int, tol, gapMin int) evidence {
	ev := evidence{hits: make([]int, len(anchors)), occupied: make([]int, len(anchors)), ragged: make([]int, len(anchors))}
	crossed := make([]bool, len(anchors))
	wide := 0
	for _, ri := range idx {
		ws := rows[ri].words
		hit := make([]bool, len(anchors))
		for wi := range ws {
			for k, a := range anchors {
				if startsAt(ws, wi, a, tol, gapMin) {
					hit[k] = true
				}
			}
		}
		for k, h := range hit {
			if h {
				ev.hits[k]++
			}
		}
		first := map[int]bool{}
		for wi, w := range ws {
			k := bandIndex(anchors, tol, w.left)
			if !first[k] {
				first[k] = true
				ev.occupied[k]++
				if !startsAt(ws, wi, anchors[k], tol, gapMin) {
					ev.ragged[k]++
				}
			}
		}
		rs, bad := crossRuns(ws, anchors, tol)
		wide += len(rs)
		for _, k := range bad {
			crossed[k] = true
		}
	}
	if wide > max(1, len(idx)/3) {
		for _, ri := range idx {
			for _, k := range crossedAnchors(rows[ri].words, anchors, tol) {
				crossed[k] = true
			}
		}
	}
	for k, c := range crossed {
		if c {
			ev.crossing = append(ev.crossing, k)
		}
	}
	return ev
}

// startsAt reports whether word wi starts at anchor a, set off from the word
// before it. A stray rule or dash glyph between two cells is not text, so the
// gap is measured from the last word before it.
func startsAt(ws []word, wi, a, tol, gapMin int) bool {
	if abs(ws[wi].left-a) > tol {
		return false
	}
	p := wi - 1
	for p >= 0 && punctOnly(ws[p].text) {
		p--
	}
	return p < 0 || ws[wi].left-(ws[p].left+ws[p].w) >= gapMin
}

// crossedAnchors lists the anchors a word of the row straddles.
func crossedAnchors(ws []word, anchors []int, tol int) []int {
	var out []int
	for k, a := range anchors {
		if k == 0 {
			continue
		}
		for _, w := range ws {
			if w.left < a-tol && w.left+w.w > a+tol {
				out = append(out, k)
				break
			}
		}
	}
	return out
}

// wideRun is one printed run of words (split by the same gap rule as
// splitCells) that straddles at least one anchor: words first..last of the
// row, placed in bands lo..hi.
type wideRun struct{ first, last, lo, hi int }

// crossRuns finds the wide runs of one row. bad lists the anchors a straddling
// word crosses when its run cannot be one wide cell: another word of the row
// starts in a band the run reaches, so the placement would be a guess.
func crossRuns(ws []word, anchors []int, tol int) (runs []wideRun, bad []int) {
	if len(ws) == 0 {
		return nil, nil
	}
	hs := make([]int, len(ws))
	for i, w := range ws {
		hs[i] = w.h
	}
	gap := 1.5 * median(hs)
	start := 0
	for i := 1; i <= len(ws); i++ {
		if i < len(ws) && float64(ws[i].left-(ws[i-1].left+ws[i-1].w)) <= gap {
			continue
		}
		run := wideRun{first: start, last: i - 1}
		start = i
		right := 0
		for _, w := range ws[run.first : run.last+1] {
			right = max(right, w.left+w.w)
		}
		run.lo = bandIndex(anchors, tol, ws[run.first].left)
		run.hi = run.lo
		for k := run.lo + 1; k < len(anchors); k++ {
			if anchors[k]+tol < right {
				run.hi = k
			}
		}
		if len(crossedAnchors(ws[run.first:run.last+1], anchors, tol)) == 0 {
			continue
		}
		runs = append(runs, run)
	}
	for _, r := range runs {
		clean := true
		for wi, w := range ws {
			if wi >= r.first && wi <= r.last {
				continue
			}
			if b := bandIndex(anchors, tol, w.left); b >= r.lo && b <= r.hi {
				clean = false
			}
		}
		if !clean {
			bad = append(bad, crossedAnchors(ws[r.first:r.last+1], anchors, tol)...)
		}
	}
	return runs, bad
}

func headerWords(r row, cells []cellText) [][]string {
	out := make([][]string, len(cells))
	for _, w := range r.words {
		k := 0
		for i, c := range cells {
			if w.left >= c.x0 {
				k = i
			}
		}
		out[k] = append(out[k], w.text)
	}
	return out
}

func candidateBands(rows []row, hdr int, data, anchors []int, tol int) []Band {
	right := 0
	for _, ri := range append([]int{hdr}, data...) {
		for _, w := range rows[ri].words {
			right = max(right, w.left+w.w)
		}
	}
	out := make([]Band, len(anchors))
	for k, a := range anchors {
		out[k] = Band{X0: a - tol, AX: a}
		if k+1 < len(anchors) {
			out[k].X1 = anchors[k+1] - tol
		} else {
			out[k].X1 = max(right, a)
		}
	}
	return out
}

// bandIndex places a word by its left edge; text left of the first anchor
// stays in band 0.
func bandIndex(anchors []int, tol, left int) int {
	k := sort.Search(len(anchors), func(i int) bool { return anchors[i]-tol > left })
	return max(k-1, 0)
}

// fill cuts the listed rows into cells inside the anchored bands, within the
// budget. Cells are cut only by validated anchors, never by a text guess.
func fill(t *TableProv, rows []row, idx []int, anchors []int, b *provBudget) {
	for i := range t.Bands {
		t.Bands[i].Anchor = true
	}
	for _, ri := range idx {
		if len(t.Lines) >= maxProvRows {
			t.Reason = append(t.Reason, reasonTruncated)
			return
		}
		per := make([]*TCell, len(anchors))
		var order []int
		cost, nw := 0, 0
		for _, w := range rows[ri].words {
			cost += len(w.text)
			nw++
		}
		if cost > b.bytes || nw > b.words {
			t.Reason = append(t.Reason, reasonTruncated)
			return
		}
		ws := rows[ri].words
		runs, bad := crossRuns(ws, anchors, t.Tol)
		if len(bad) > 0 {
			t.Reason = append(t.Reason, reasonSkipped)
			t.Partial = true
			continue
		}
		inRun := map[int]*wideRun{}
		for i := range runs {
			for wi := runs[i].first; wi <= runs[i].last; wi++ {
				inRun[wi] = &runs[i]
			}
		}
		for wi, w := range ws {
			k := bandIndex(anchors, t.Tol, w.left)
			span := 0
			if r := inRun[wi]; r != nil {
				k, span = r.lo, r.hi-r.lo
			}
			c := per[k]
			if c == nil {
				c = &TCell{Band: k, Span: span, Line: ri + 1, X0: w.left, X1: w.left + w.w}
				per[k] = c
				order = append(order, k)
			}
			txt := w.text
			if w.unclear {
				txt, c.Unclear = "[unclear]", true
			}
			if c.Text != "" {
				c.Text += " "
			}
			c.Text += txt
			c.X0, c.X1 = min(c.X0, w.left), max(c.X1, w.left+w.w)
			c.Boxes = append(c.Boxes, WordBox{X0: w.left, Y0: w.top, X1: w.left + w.w, Y1: w.top + w.h, Conf: w.conf, Text: w.text, Unclear: w.unclear})
		}
		sort.Ints(order)
		line := make([]TCell, 0, len(order))
		for _, k := range order {
			line = append(line, *per[k])
		}
		t.Lines = append(t.Lines, line)
		b.bytes -= cost
		b.words -= nw
	}
}
