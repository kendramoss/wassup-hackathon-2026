package confidential

import (
	"crypto/sha256"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// typedRegions is the process-local record of the table regions this process
// rendered from typed tables (cells projected from authenticated parsed bytes,
// each validated for its column's role). It is the only exemption from the
// table-region taint. The proof is in-process: a region is exempt only if it
// matches, line for line and cell for cell, a region registered by
// RegisterTypedText in this process. Nothing a client or a model writes (a
// wrapper, a marker, a dialect) can add to it; a region this process did not
// render (another process, a restart, forged text) is untyped and tainted.
var typedRegions = &typedRegistry{by: map[[32]byte][]*typedSig{}}

const maxTypedRegions = 1 << 16

// typedSig is one region: its skeleton (line heads and cell counts) and the
// cells of every line in comparison form.
type typedSig struct {
	skel  [32]byte
	cells [][]string
}

type typedRegistry struct {
	mu    sync.Mutex
	by    map[[32]byte][]*typedSig
	order []*typedSig
}

func (r *typedRegistry) add(s *typedSig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.by[s.skel] {
		if sameCells(o.cells, s.cells) {
			return
		}
	}
	if len(r.order) >= maxTypedRegions {
		old := r.order[0]
		r.order = r.order[1:]
		list := r.by[old.skel]
		for i, o := range list {
			if o == old {
				r.by[old.skel] = append(list[:i:i], list[i+1:]...)
				break
			}
		}
		if len(r.by[old.skel]) == 0 {
			delete(r.by, old.skel)
		}
	}
	r.by[s.skel] = append(r.by[s.skel], s)
	r.order = append(r.order, s)
}

// has reports whether s is a registered region. A cell of s that is a token,
// or holds tokens where the registered cell held text (the same typed region
// after its known values were replaced by tokens), is that registered cell.
// A cell with any plain text the registered cell lacks is not.
func (r *typedRegistry) has(s *typedSig) bool {
	r.mu.Lock()
	cands := append([]*typedSig(nil), r.by[s.skel]...)
	r.mu.Unlock()
	for _, o := range cands {
		if coversCells(o.cells, s.cells) {
			return true
		}
	}
	return false
}

func sameCells(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
		for j := range a[i] {
			if a[i][j] != b[i][j] {
				return false
			}
		}
	}
	return true
}

var reTokenClass = regexp.MustCompile(`\[[A-Z]+\]`)

// coversCells reports whether every cell of chk is the registered cell, or is
// the registered cell with parts replaced by tokens.
func coversCells(reg, chk [][]string) bool {
	if len(reg) != len(chk) {
		return false
	}
	for i := range reg {
		if len(reg[i]) != len(chk[i]) {
			return false
		}
		for j := range reg[i] {
			if !cellCovers(reg[i][j], chk[i][j]) {
				return false
			}
		}
	}
	return true
}

func cellCovers(reg, chk string) bool {
	if reg == chk {
		return true
	}
	locs := reTokenClass.FindAllStringIndex(chk, -1)
	if len(locs) == 0 {
		return false
	}
	var b strings.Builder
	b.WriteString("^")
	prev := 0
	for _, l := range locs {
		b.WriteString(regexp.QuoteMeta(chk[prev:l[0]]))
		b.WriteString(".*?")
		prev = l[1]
	}
	b.WriteString(regexp.QuoteMeta(chk[prev:]))
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	return err == nil && re.MatchString(reg)
}

// keyForm is the comparison form of one cell: every token read as its class,
// quote and escape characters dropped (a JSON or CSV encoding of the same
// text is the same cell).
func keyForm(s string) string {
	s = strings.ReplaceAll(s, "\\n", "\n")
	s = TokenPattern.ReplaceAllStringFunc(s, func(tok string) string {
		if j := strings.IndexByte(tok, '_'); j > 1 {
			return tok[:j] + "]"
		}
		return "[]"
	})
	return strings.TrimSpace(strings.NewReplacer("\"", "", "\\", "").Replace(s))
}

func newSig(heads []string, cells [][]string) *typedSig {
	h := sha256.New()
	for i, head := range heads {
		h.Write([]byte(head))
		h.Write([]byte{0})
		h.Write([]byte(strconv.Itoa(len(cells[i]))))
		h.Write([]byte{'\n'})
	}
	s := &typedSig{cells: cells}
	copy(s.skel[:], h.Sum(nil))
	return s
}

// regionSig reads the lines of one OCR-dialect region.
func regionSig(lines []string, idx []int) *typedSig {
	var heads []string
	var cells [][]string
	for _, i := range idx {
		body := strings.TrimRight(lines[i], "\r\n")
		if j := strings.Index(body, "\\n"); j >= 0 {
			body = body[:j]
		}
		if j := strings.IndexByte(body, '\n'); j >= 0 {
			body = body[:j]
		}
		prefix := reOCRLine.FindString(body)
		content := body[len(prefix):]
		var row []string
		for _, c := range tableCells(content, '|') {
			row = append(row, keyForm(content[c.s:c.e]))
		}
		heads = append(heads, strings.TrimSpace(prefix))
		cells = append(cells, row)
	}
	return newSig(heads, cells)
}

// RegisterTypedText records the table regions of text this process just
// rendered from typed tables, so projecting them again (the send guard, a
// later request in this process) does not taint them. Call it only with text
// built from projected typed tables, never with client, file or model text.
func RegisterTypedText(text string) {
	n := normalizeSource(text)
	for _, text := range []string{maskSheets(n.text, n.sheetArea), n.text} {
		lines := strings.SplitAfter(text, "\n")
		for _, rg := range tableRegions(lines, false) {
			if rg.stem {
				typedRegions.add(regionSig(lines, rg.lines))
			}
		}
	}
	for _, block := range sheetBlocks(n) {
		if sheetBlockHasStem(n.text, block) {
			typedRegions.add(sheetSig(n.text, block))
		}
	}
}
