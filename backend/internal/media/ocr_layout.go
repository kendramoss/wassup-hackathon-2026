package media

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type word struct {
	left, top, w, h int
	conf            float64
	text            string
	block, par, ln  int
	unclear         bool
}

// parseTSV reads Tesseract's TSV output: level page block par line word left
// top width height conf text. Only level-5 (word) rows with text are kept.
func parseTSV(b []byte) []word {
	var out []word
	for i, line := range strings.Split(string(b), "\n") {
		if i == 0 || line == "" {
			continue
		}
		f := strings.SplitN(strings.TrimRight(line, "\r"), "\t", 12)
		if len(f) < 12 || f[0] != "5" {
			continue
		}
		n := func(s string) int { v, _ := strconv.Atoi(s); return v }
		conf, err := strconv.ParseFloat(f[10], 64)
		if err != nil || conf < 0 {
			continue
		}
		t := cleanWord(f[11])
		if t == "" {
			continue
		}
		out = append(out, word{left: n(f[6]), top: n(f[7]), w: n(f[8]), h: n(f[9]), conf: conf, text: t,
			block: n(f[2]), par: n(f[3]), ln: n(f[4])})
	}
	return out
}

// cleanWord removes control and invisible characters and refuses a word
// that is not valid text.
func cleanWord(s string) string {
	if !utf8.ValidString(s) {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == utf8.RuneError, unicode.IsControl(r), unicode.Is(unicode.Cf, r), unicode.Is(unicode.Co, r):
			continue
		case unicode.IsSpace(r):
			continue
		}
		b.WriteRune(r)
	}
	t := b.String()
	if len(t) > 120 {
		return ""
	}
	return t
}

// gridArtefact reports whether a low-confidence punctuation-only token is a
// table border or rule rather than a sign, separator or unit mark. A lone
// "-", "+", ".", "%", "/" or similar next to a value can change that value,
// so it is NEVER dropped: it stays as a word and becomes "[unclear]" when its
// confidence is low. Only vertical-bar/underscore/box glyphs, runs of two or
// more rule characters, and a dash far wider than the text are artefacts.
func gridArtefact(w word, lineHeight float64) bool {
	if !punctOnly(w.text) || w.conf >= 80 {
		return false
	}
	runes := []rune(w.text)
	const ruleGlyphs = "|¦_=~‖│┃─━"
	const dashes = "-—–‒"
	allRule, allDash := true, true
	for _, r := range runes {
		if !strings.ContainsRune(ruleGlyphs, r) {
			allRule = false
		}
		if !strings.ContainsRune(dashes, r) {
			allDash = false
		}
	}
	switch {
	case allRule && (len(runes) > 1 || strings.ContainsRune("|¦_‖│┃─━", runes[0])):
		return true
	case allDash && len(runes) > 1:
		return true
	case allDash && lineHeight > 0 && float64(w.w) > 3*lineHeight:
		return true // a single dash stretched across a column is a rule
	case allDash && lineHeight > 0 && float64(w.h) > lineHeight && w.h >= 2*w.w:
		// #1318: a dash taller than the text and at most half as wide as it is
		// tall is a vertical cell border read as "—"; a real dash is wide and flat.
		return true
	}
	return false
}

func punctOnly(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func hasDigit(s string) bool {
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// judge marks unclear words, drops table-rule artefacts and decides whether
// the page is readable.
func (o *OCR) judge(ws []word) (kept []word, st PageStats) {
	var sum float64
	hs := make([]int, len(ws))
	for i, w := range ws {
		hs[i] = w.h
	}
	lineH := median(hs)
	for _, w := range ws {
		if gridArtefact(w, lineH) {
			continue // a table rule or border: no value
		}
		need := o.cfg.MinWordConfidence
		if hasDigit(w.text) {
			need += 10 // an amount, code or date misread changes its meaning
		}
		if w.conf < need {
			w.unclear = true
			st.Unclear++
		}
		st.Words++
		sum += w.conf
		kept = append(kept, w)
	}
	if st.Words > 0 {
		st.MeanConfidence = sum / float64(st.Words)
	}
	kh := make([]int, len(kept))
	for i, w := range kept {
		kh[i] = w.h
	}
	st.TextHeight = int(median(kh))
	clear := st.Words - st.Unclear
	st.Readable = clear >= 3 && st.TextHeight >= minTextHeight && st.MeanConfidence >= o.cfg.MinPageConfidence &&
		float64(st.Unclear) <= o.cfg.MaxUnclearFraction*float64(st.Words)
	return kept, st
}

const (
	// minTextHeight is the smallest median word height (pixels) read at all.
	minTextHeight = 14
	// smallTextHeight is the median word height below which small print is
	// enlarged, and goodTextHeight is what it is enlarged to.
	smallTextHeight = 22
	goodTextHeight  = 30
)

type row struct {
	words []word
	top   float64
	bot   float64
}

func median(v []int) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]int(nil), v...)
	sort.Ints(s)
	return float64(s[len(s)/2])
}

// buildRows groups words into printed lines, merging engine lines that sit
// on the same baseline band.
func buildRows(ws []word) []row {
	type key struct{ b, p, l int }
	byLine := map[key]*row{}
	var order []key
	for _, w := range ws {
		k := key{w.block, w.par, w.ln}
		r := byLine[k]
		if r == nil {
			r = &row{top: float64(w.top), bot: float64(w.top + w.h)}
			byLine[k] = r
			order = append(order, k)
		}
		r.words = append(r.words, w)
		r.top = math.Min(r.top, float64(w.top))
		r.bot = math.Max(r.bot, float64(w.top+w.h))
	}
	rows := make([]*row, 0, len(order))
	for _, k := range order {
		rows = append(rows, byLine[k])
	}
	sort.SliceStable(rows, func(i, j int) bool { return (rows[i].top + rows[i].bot) < (rows[j].top + rows[j].bot) })
	var merged []*row
	for _, r := range rows {
		if n := len(merged); n > 0 {
			p := merged[n-1]
			overlap := math.Min(p.bot, r.bot) - math.Max(p.top, r.top)
			small := math.Min(p.bot-p.top, r.bot-r.top)
			if small > 0 && overlap > 0.5*small {
				p.words = append(p.words, r.words...)
				p.top, p.bot = math.Min(p.top, r.top), math.Max(p.bot, r.bot)
				continue
			}
		}
		merged = append(merged, r)
	}
	out := make([]row, len(merged))
	for i, r := range merged {
		sort.SliceStable(r.words, func(a, b int) bool { return r.words[a].left < r.words[b].left })
		out[i] = *r
	}
	return out
}

type cellText struct {
	x0, x1 int
	text   string
}

// splitCells joins words of one row into cells; a gap wider than one and a
// half word heights starts a new cell.
func splitCells(r row) []cellText {
	hs := make([]int, len(r.words))
	for i, w := range r.words {
		hs[i] = w.h
	}
	gap := 1.5 * median(hs)
	var cells []cellText
	var parts []string
	var x0, x1 int
	flush := func() {
		if len(parts) > 0 {
			cells = append(cells, cellText{x0: x0, x1: x1, text: strings.Join(parts, " ")})
			parts = nil
		}
	}
	for i, w := range r.words {
		t := w.text
		if w.unclear {
			t = "[unclear]"
		}
		if i == 0 || float64(w.left-x1) > gap {
			flush()
			x0 = w.left
		}
		if len(parts) > 0 && parts[len(parts)-1] == "[unclear]" && t == "[unclear]" {
			x1 = w.left + w.w
			continue
		}
		parts = append(parts, t)
		x1 = w.left + w.w
	}
	flush()
	return cells
}

const maxColumns = 16

// layout renders rows as text. Rows inside the table region are aligned to
// shared column bands so that an empty cell stays an empty cell instead of
// shifting its neighbours left.
func layout(rows []row) (string, []string, int) {
	cells := make([][]cellText, len(rows))
	first, last := -1, -1
	var spans [][2]int
	for i, r := range rows {
		cells[i] = splitCells(r)
		if len(cells[i]) >= 2 {
			if first < 0 {
				first = i
			}
			last = i
			for _, c := range cells[i] {
				spans = append(spans, [2]int{c.x0, c.x1})
			}
		}
	}
	var bands [][2]int
	sort.Slice(spans, func(i, j int) bool { return spans[i][0] < spans[j][0] })
	for _, s := range spans {
		if n := len(bands); n > 0 && s[0] <= bands[n-1][1] {
			bands[n-1][1] = max(bands[n-1][1], s[1])
			continue
		}
		bands = append(bands, s)
	}
	aligned := first >= 0 && len(bands) >= 2 && len(bands) <= maxColumns
	// bandOf returns the one band a cell sits in, or -1 for text that spans
	// several columns (prose, titles).
	bandOf := func(c cellText) int {
		hit := -1
		for j, bd := range bands {
			if min(c.x1, bd[1]) > max(c.x0, bd[0]) {
				if hit >= 0 {
					return -1
				}
				hit = j
			}
		}
		return hit
	}
	// Single-cell rows directly under the table that fit one column are the
	// table's last rows with every other column empty.
	if aligned {
		for i := last + 1; i < len(rows) && len(cells[i]) == 1 && bandOf(cells[i][0]) >= 0; i++ {
			if rows[i].top-rows[i-1].bot > 2.5*(rows[i].bot-rows[i].top) {
				break
			}
			last = i
		}
	}
	var b strings.Builder
	var unclear []string
	for i := range rows {
		var line string
		if aligned && i >= first && i <= last && (len(cells[i]) > 1 || bandOf(cells[i][0]) >= 0) {
			cols := make([]string, len(bands))
			for _, c := range cells[i] {
				best, bestOv := 0, -1
				for j, bd := range bands {
					ov := min(c.x1, bd[1]) - max(c.x0, bd[0])
					if ov > bestOv {
						best, bestOv = j, ov
					}
				}
				if cols[best] != "" {
					cols[best] += " "
				}
				cols[best] += c.text
			}
			for j := range cols {
				if cols[j] == "" {
					cols[j] = "(blank)"
				}
			}
			line = strings.Join(cols, " | ")
		} else {
			t := make([]string, len(cells[i]))
			for j, c := range cells[i] {
				t[j] = c.text
			}
			line = strings.Join(t, " ")
		}
		if strings.Contains(line, "[unclear]") {
			unclear = append(unclear, fmt.Sprintf("row %d has text that could not be read reliably", i+1))
		}
		fmt.Fprintf(&b, "L%d: %s\n", i+1, line)
	}
	return strings.TrimRight(b.String(), "\n"), unclear, len(rows)
}

// readPage runs OCR (with one orientation retry) and returns the page's
// stats, its layout text and, when unreadable, a fixed reason.
func (o *OCR) readPage(ctx context.Context, dir string, pg page) (PageStats, string, string, []string, []row, error) {
	if pg.err != nil {
		return PageStats{RenderMS: pg.renderMS}, "", "the page could not be rendered", nil, nil, nil
	}
	start := time.Now()
	st := PageStats{RenderMS: pg.renderMS}
	_, bestWords, bestSt, err := o.attempt(ctx, dir, pg.path, 6)
	if err != nil {
		st.OCRMS = time.Since(start).Milliseconds()
		if errors.Is(err, errUnavailable) {
			return st, "", "", nil, nil, refuse(CodeUnavailable)
		}
		return st, "", "the page could not be read in time", nil, nil, nil
	}
	rot := 0
	// Small print is where Tesseract is confidently wrong. Enlarge once and
	// keep whichever reading is more confident; if the text stays small the
	// page is refused rather than trusted.
	if pg.canRot && bestSt.Words > 0 && bestSt.TextHeight < smallTextHeight {
		if f := (goodTextHeight + bestSt.TextHeight - 1) / max(bestSt.TextHeight, 1); f >= 2 && f <= 4 {
			if up, ok := scaleFile(pg.path, f); ok {
				if _, w2, s2, err2 := o.attempt(ctx, dir, up, 6); err2 == nil && (s2.Readable || s2.MeanConfidence > bestSt.MeanConfidence) {
					bestWords, bestSt = w2, s2
					pg.path = up
				}
			}
		}
	}
	if !bestSt.Readable && pg.canRot {
		if deg := o.orientation(ctx, dir, pg.path); deg != 0 {
			st.RotationAttempts++
			if rp, ok := rotateFile(pg.path, deg); ok {
				if _, w2, s2, err2 := o.attempt(ctx, dir, rp, 6); err2 == nil && s2.Readable && s2.MeanConfidence >= bestSt.MeanConfidence {
					bestWords, bestSt, rot = w2, s2, deg
				}
			}
		}
	}
	st.OCRMS = time.Since(start).Milliseconds()
	st.Words, st.Unclear, st.MeanConfidence, st.Readable, st.Rotated, st.TextHeight = bestSt.Words, bestSt.Unclear, bestSt.MeanConfidence, bestSt.Readable, rot, bestSt.TextHeight
	if !st.Readable {
		return st, "", "the page text could not be read with enough confidence", nil, nil, nil
	}
	if bestSt.Unclear > 0 {
		bestWords, bestSt = o.confirmUnclear(ctx, dir, pg.path, bestWords, bestSt)
	}
	prov := buildRows(bestWords)
	text, unclear, rows := layout(prov)
	st.Rows = rows
	return st, text, "", unclear, prov, nil
}

func (o *OCR) attempt(ctx context.Context, dir, path string, psm int) ([]byte, []word, PageStats, error) {
	pctx, cancel := context.WithTimeout(ctx, o.cfg.PageTimeout)
	defer cancel()
	out, err := o.exec(pctx, dir, o.cfg.Tesseract, []string{path, "stdout", "-l", "eng", "--oem", "1", "--psm", fmt.Sprint(psm), "tsv"}, nil)
	if err != nil {
		return nil, nil, PageStats{}, err
	}
	kept, st := o.judge(parseTSV(out))
	return out, kept, st, nil
}

// confirmUnclear reads the page a second time with a different page-segmentation
// mode. A low-confidence word without digits is kept only when the second
// reading puts the same text in the same place with enough confidence; every
// other unclear word stays unclear. Short words in narrow table cells ("fan",
// "switch") are often read right but scored low by the first pass alone.
func (o *OCR) confirmUnclear(ctx context.Context, dir, path string, ws []word, st PageStats) ([]word, PageStats) {
	_, second, _, err := o.attempt(ctx, dir, path, 11)
	if err != nil || len(second) == 0 {
		return ws, st
	}
	out := make([]word, len(ws))
	copy(out, ws)
	for i, w := range out {
		if !w.unclear || !plainWord(w.text) {
			continue
		}
		for _, s := range second {
			if s.unclear || s.text != w.text || boxOverlap(w, s) < 0.5 {
				continue
			}
			out[i].unclear = false
			st.Unclear--
			break
		}
	}
	return out, st
}

// plainWord is at least three letters and nothing else, so a part number or a
// misread digit ("Pl" for "P1") is never confirmed. Letters joined by single
// underscores ("cord_knobs_covers", a group code, #1318) count as one word; a
// trailing ";" or "," separating list items is allowed.
func plainWord(s string) bool {
	s = strings.TrimRight(s, ";,")
	n := 0
	prevUnderscore := true // no leading underscore
	for _, r := range s {
		switch {
		case unicode.IsLetter(r):
			n++
			prevUnderscore = false
		case r == '_' && !prevUnderscore:
			prevUnderscore = true
		default:
			return false
		}
	}
	return n >= 3 && !prevUnderscore
}

// boxOverlap is the intersection of two word boxes over their union.
func boxOverlap(a, b word) float64 {
	x0, y0 := max(a.left, b.left), max(a.top, b.top)
	x1, y1 := min(a.left+a.w, b.left+b.w), min(a.top+a.h, b.top+b.h)
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	in := float64((x1 - x0) * (y1 - y0))
	return in / (float64(a.w*a.h+b.w*b.h) - in)
}
