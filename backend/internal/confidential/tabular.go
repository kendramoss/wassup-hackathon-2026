package confidential

import (
	"container/list"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// ErrTabularParty refuses text that looks like a table and names a supplier,
// contact or other party: nothing has been sent anywhere. It wraps
// ErrAmbiguousEntity so every caller that already refuses keeps refusing.
var ErrTabularParty = fmt.Errorf("%w: party details in pasted table text", ErrAmbiguousEntity)

// TabularPartyMessage is the fixed, value-free text the user sees when the
// party details could not be left out (tabular_drop.go).
const TabularPartyMessage = "A table here lists suppliers or contacts, and we couldn't leave them out safely. A check doesn't need them: delete those details and try again."

// tabularPolicy is what the untyped-tabular refusal needs beyond the text: the
// scope that typed regions were registered under and the check for a value the
// case already knows. A nil policy applies no refusal.
type tabularPolicy struct {
	scope   string
	known   func(string) bool
	matched bool
	groups  map[string]bool
}

// maxTabularCell is the longest cell, in runes, of a delimiter-split line that
// still reads as a table row. A line with a longer cell is a sentence that
// happens to hold a comma, ';' or '|' (every ruling and narrative does), not a
// pasted row: it keeps the prose behaviour. Set it to 0 for the literal rule.
const maxTabularCell = 60

// tabularLine reports whether a line is part of a table: an "L<k>: " row
// prefix, or at least two non-empty cells split by '|', a tab, ',' or ';'
// (markdown rows and separators included), none longer than maxTabularCell.
// No header is read.
func tabularLine(body string) bool {
	if reOCRLine.MatchString(body) {
		return true
	}
	n := 0
	commasOnly := !strings.ContainsAny(body, "|\t;")
	for _, c := range strings.FieldsFunc(body, func(r rune) bool { return r == '|' || r == '\t' || r == ',' || r == ';' }) {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if maxTabularCell > 0 && utf8.RuneCountInString(c) > maxTabularCell {
			return false
		}
		if n > 0 && commasOnly && proseJoin[strings.SplitN(c, " ", 2)[0]] {
			return false // "..., and the good's FOB price" is a sentence
		}
		n++
	}
	return n >= 2
}

// proseJoin are the lowercase words that start a clause after a comma in a
// sentence, never a table cell: a comma-split line with one is prose.
var proseJoin = map[string]bool{"and": true, "or": true, "but": true, "which": true, "while": true, "so": true, "then": true}

// countryPartyWords are the generic party words a place label may carry:
// "China suppliers" names where bought-in parts come from, not who sells them.
var countryPartyWords = map[string]bool{
	"supplier": true, "suppliers": true, "subsupplier": true, "subsuppliers": true,
	"vendor": true, "vendors": true, "manufacturer": true, "manufacturers": true,
	"maker": true, "makers": true, "seller": true, "sellers": true,
	"exporter": true, "exporters": true,
}

func cellWords(cell string) []string {
	return strings.Fields(squash(TokenPattern.ReplaceAllString(cell, " ")))
}

// countryPartyWordsLabel reports whether words are only a country name and
// generic party words: "China suppliers", or with eitherOrder also "Vendors
// Vietnam" and "Suppliers (China)". Every word must be one or the other:
// "Shenzhen Brightway suppliers", "China suppliers Ltd" and "China contact" are
// not labels. Country codes do not count, only names (and the picker's UK, US,
// USA).
func countryPartyWordsLabel(words []string, eitherOrder bool) bool {
	n := len(words)
	if n < 2 || n > 8 {
		return false
	}
	party := func(ws []string) bool {
		for _, w := range ws {
			if !countryPartyWords[w] {
				return false
			}
		}
		return len(ws) > 0
	}
	country := func(ws []string) bool {
		name := strings.Join(ws, " ")
		if _, ok := domain.KnownCountry(name); ok {
			return true
		}
		return len(name) > 3 && domain.ISOCountry(name)
	}
	for k := 1; k < n; k++ {
		if country(words[:k]) && party(words[k:]) || eitherOrder && party(words[:k]) && country(words[k:]) {
			return true
		}
	}
	return false
}

// placeWords may stand before a country label that ends a cell: the facts the
// page writes say "lens: made in China at China suppliers, China".
var placeWords = map[string]bool{"at": true, "in": true, "from": true, "by": true}

// partyCell is stemCell for the untyped-tabular rule. A country label is a
// place, not a party: a cell that is one, or that ends in one after "at",
// "in", "from" or "by", holds a party word only if the rest of it does.
func partyCell(cell string) bool {
	if !stemCell(cell) {
		return false
	}
	words := cellWords(cell)
	if countryPartyWordsLabel(words, true) {
		return false
	}
	for k := 1; k < len(words)-1; k++ {
		if placeWords[words[k-1]] && countryPartyWordsLabel(words[k:], false) {
			return stemCell(strings.Join(words[:k], " "))
		}
	}
	return true
}

// lineHasStem reports whether any cell of a tabular line, or a whole prose
// line, holds a party word.
func lineHasStem(body string, tabular bool) bool {
	if !tabular {
		return partyCell(body)
	}
	if loc := reOCRLine.FindStringIndex(body); loc != nil {
		body = body[loc[1]:]
	}
	for _, c := range strings.FieldsFunc(body, func(r rune) bool { return r == '|' || r == '\t' || r == ',' || r == ';' }) {
		if partyCell(c) {
			return true
		}
	}
	return false
}

// partyTabular reports whether a tabular line (not exempt) holds a party word,
// or a one-cell line within three lines before one does.
func partyTabular(lines []string, exempt []bool) bool {
	tab := make([]bool, len(lines))
	stem := make([]bool, len(lines))
	for i, l := range lines {
		body := strings.TrimRight(l, "\r\n")
		tab[i] = tabularLine(body)
		stem[i] = strings.TrimSpace(body) != "" && lineHasStem(body, tab[i])
	}
	for i := range lines {
		if !stem[i] || exempt != nil && exempt[i] {
			continue
		}
		if tab[i] {
			return true
		}
		if utf8.RuneCountInString(strings.TrimSpace(strings.TrimRight(lines[i], "\r\n"))) > maxTabularCell && maxTabularCell > 0 {
			continue
		}
		for j := i + 1; j < len(lines) && j <= i+3; j++ {
			if tab[j] && (exempt == nil || !exempt[j]) {
				return true
			}
		}
	}
	return false
}

// refuses applies the rule to normalized text: a party word on a tabular line
// refuses it unless this scope registered the exact region from typed tables.
func (pol *tabularPolicy) refuses(n normText) bool {
	lines := strings.SplitAfter(n.text, "\n")
	exempt := make([]bool, len(lines))
	any := false
	for _, rg := range tableRegions(lines, false) {
		if rg.stem && pol.hasRegion(lines, rg.lines) {
			for _, i := range rg.lines {
				exempt[i] = true
			}
			any = true
		}
	}
	if masked := strings.SplitAfter(maskSheets(n.text, n.sheetArea), "\n"); len(masked) == len(lines) {
		for _, rg := range tableRegions(masked, false) {
			if rg.stem && pol.hasRegion(masked, rg.lines) {
				for _, i := range rg.lines {
					exempt[i] = true
				}
				any = true
			}
		}
	}
	if blocks := sheetBlocks(n); len(blocks) > 0 {
		starts := make([]int, len(lines))
		off := 0
		for i, l := range lines {
			starts[i] = off
			off += len(l)
		}
		for _, b := range blocks {
			if !sheetBlockHasStem(n.text, b) || !pol.hasSheet(n.text, b) {
				continue
			}
			for _, ln := range b {
				for _, c := range ln.cells {
					i := sort.Search(len(starts), func(k int) bool { return starts[k] > c.s }) - 1
					if i >= 0 {
						exempt[i] = true
						any = true
					}
				}
			}
		}
	}
	if !any {
		exempt = nil
	} else {
		pol.matched = true
	}
	return partyTabular(lines, exempt)
}

// rawTabularParty is the rule for raw fallback text, which is never typed.
func rawTabularParty(text string) bool {
	return partyTabular(strings.SplitAfter(normalizeSource(text).text, "\n"), nil)
}

// keyForm is the comparison form of one cell: JSON escapes read, every token
// one placeholder, quote and escape characters dropped.
func keyForm(s string, known func(string) bool) string {
	s = strings.ReplaceAll(s, "\\n", "\n")
	s = strings.NewReplacer("\"", "", "\\", "", "\x01", "").Replace(s)
	s = TokenPattern.ReplaceAllString(s, tokenPlaceholder)
	s = strings.TrimSpace(s)
	if s != "" && s != tokenPlaceholder && known != nil && known(s) {
		return tokenPlaceholder
	}
	return s
}

// tokenPlaceholder stands for a token or a value the case knows in a canonical
// region. It holds a control character, which a cell never keeps, so no text
// a client writes can spell it.
const tokenPlaceholder = "\x01T\x01"

func regionHash(lines []string, idx []int, known func(string) bool) [32]byte {
	c := regionChain(lines, idx, known)
	return c[len(c)-1]
}

// regionChain is the hash of the first k lines of a region for every k: a
// region cut at a line boundary (the document text a provider request keeps is
// bounded) hashes as the prefix it is.
func regionChain(lines []string, idx []int, known func(string) bool) [][32]byte {
	var chain [][32]byte
	h := sha256.New()
	h.Write([]byte{'O'})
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
		h.Write([]byte(strings.TrimSpace(prefix)))
		for _, c := range tableCells(content, '|') {
			h.Write([]byte{0})
			h.Write([]byte(keyForm(content[c.s:c.e], known)))
		}
		h.Write([]byte{'\n'})
		var k [32]byte
		copy(k[:], h.Sum(nil))
		chain = append(chain, k)
	}
	if len(chain) == 0 {
		var k [32]byte
		copy(k[:], h.Sum(nil))
		chain = append(chain, k)
	}
	return chain
}

func sheetHash(t string, block []sheetLine, known func(string) bool) [32]byte {
	c := sheetChain(t, block, known)
	return c[len(c)-1]
}

func sheetChain(t string, block []sheetLine, known func(string) bool) [][32]byte {
	var chain [][32]byte
	h := sha256.New()
	h.Write([]byte{'S'})
	for _, ln := range block {
		h.Write([]byte{byte(ln.kind), '#'})
		h.Write([]byte(itoa(ln.row)))
		for _, c := range ln.cells {
			h.Write([]byte{0})
			h.Write([]byte(keyForm(t[c.s:c.e], known)))
		}
		h.Write([]byte{'\n'})
		var k [32]byte
		copy(k[:], h.Sum(nil))
		chain = append(chain, k)
	}
	if len(chain) == 0 {
		var k [32]byte
		copy(k[:], h.Sum(nil))
		chain = append(chain, k)
	}
	return chain
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// Typed regions: the process-local record of the table regions one scope
// (tenant, case and source) rendered from typed tables, the cells projected
// from authenticated parsed bytes and validated for their column's role. It is
// the only exemption from the untyped-tabular refusal. The proof is in-process
// and exact: a region is exempt only if the hash of its canonical form
// (tokens read as one placeholder, values the case knows likewise) was
// registered by the same scope. There is no pattern or wildcard matching, a
// different scope never matches, and nothing a client or model writes can add
// an entry. Bounded by bytes per scope and in total with LRU eviction; an
// evicted region only loses the exemption (the request is refused).
const (
	maxTypedScopeBytes = 8 << 20
	maxTypedTotalBytes = 256 << 20
	typedEntryOverhead = 96
)

var typedRegions = newTypedRegistry(maxTypedScopeBytes, maxTypedTotalBytes)

type typedEntry struct {
	scope string
	hash  [32]byte
	size  int
	sel   *list.Element
	gel   *list.Element
}

type typedScope struct {
	entries map[[32]byte]*typedEntry
	lru     *list.List
	bytes   int
}

type typedRegistry struct {
	mu       sync.Mutex
	scopes   map[string]*typedScope
	global   *list.List
	total    int
	maxScope int
	maxTotal int
}

func newTypedRegistry(maxScope, maxTotal int) *typedRegistry {
	return &typedRegistry{scopes: map[string]*typedScope{}, global: list.New(), maxScope: maxScope, maxTotal: maxTotal}
}

func (r *typedRegistry) drop(e *typedEntry) {
	s := r.scopes[e.scope]
	s.lru.Remove(e.sel)
	r.global.Remove(e.gel)
	delete(s.entries, e.hash)
	s.bytes -= e.size
	r.total -= e.size
	if len(s.entries) == 0 {
		delete(r.scopes, e.scope)
	}
}

// add registers one region of the given canonical size (bytes).
func (r *typedRegistry) add(scope string, h [32]byte, size int) {
	size += typedEntryOverhead
	if size > r.maxScope {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.scopes[scope]
	if s == nil {
		s = &typedScope{entries: map[[32]byte]*typedEntry{}, lru: list.New()}
		r.scopes[scope] = s
	}
	if e, ok := s.entries[h]; ok {
		s.lru.MoveToFront(e.sel)
		r.global.MoveToFront(e.gel)
		return
	}
	e := &typedEntry{scope: scope, hash: h, size: size}
	e.sel = s.lru.PushFront(e)
	e.gel = r.global.PushFront(e)
	s.entries[h] = e
	s.bytes += size
	r.total += size
	for s.bytes > r.maxScope && s.lru.Len() > 1 {
		r.drop(s.lru.Back().Value.(*typedEntry))
	}
	for r.total > r.maxTotal && r.global.Len() > 1 {
		r.drop(r.global.Back().Value.(*typedEntry))
	}
}

func (r *typedRegistry) has(scope string, h [32]byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.scopes[scope]
	if s == nil {
		return false
	}
	e, ok := s.entries[h]
	if ok {
		s.lru.MoveToFront(e.sel)
		r.global.MoveToFront(e.gel)
	}
	return ok
}

func (r *typedRegistry) stats() (scopes, entries, bytes int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.scopes {
		entries += len(s.entries)
	}
	return len(r.scopes), entries, r.total
}

// typedKey scopes the registry: tenant and case. The scope's Source is the
// route label of one operation, not a stable id, so it is not part of the key.
func (s Scope) typedKey() string { return s.Tenant + "\x00" + s.Case }

// knownCell reports whether a cell is a value this context already tokenized
// or that the case inventory spells: the detector replaces it by a token, so a
// token and the value are one cell.
func (p *Projector) knownCell() func(string) bool {
	var set map[string]bool
	return func(cell string) bool {
		if set == nil {
			set = map[string]bool{}
			for _, e := range p.vocab.snapshotEntries() {
				set[strings.ToLower(strings.Join(strings.Fields(e.Value), " "))] = true
			}
		}
		if set[strings.ToLower(strings.Join(strings.Fields(cell), " "))] {
			return true
		}
		return p.inv != nil && p.inv.Contains(cell)
	}
}

func (p *Projector) tabularPolicy() *tabularPolicy {
	return &tabularPolicy{scope: p.scope.typedKey(), known: p.knownCell(), groups: p.groups}
}

// RegisterTypedText records, for this scope, the table regions of text just
// rendered from typed tables projected by this projector, so projecting them
// again (the send guard, a later request of the same case or source) is not
// refused. Call it only with text built from projected typed tables, never
// with client, file or model text.
func (p *Projector) RegisterTypedText(text string) {
	scope, known := p.scope.typedKey(), p.knownCell()
	n := normalizeSource(text)
	for _, variant := range []string{maskSheets(n.text, n.sheetArea), n.text} {
		lines := strings.SplitAfter(variant, "\n")
		for _, rg := range tableRegions(lines, false) {
			if rg.stem {
				size := 0
				for _, i := range rg.lines {
					size += len(lines[i])
				}
				addChain(scope, regionChain(lines, rg.lines, known), size)
				addChain(scope, regionChain(lines, rg.lines, nil), size)
			}
		}
	}
	for _, b := range sheetBlocks(n) {
		if sheetBlockHasStem(n.text, b) {
			size := 0
			for _, ln := range b {
				for _, c := range ln.cells {
					size += c.e - c.s
				}
			}
			addChain(scope, sheetChain(n.text, b, known), size)
			addChain(scope, sheetChain(n.text, b, nil), size)
		}
	}
}

// refusesText applies refuses to text. A JSON document is read by its decoded
// string values, so the structural commas of an encoded message are not table
// delimiters while every string it carries is still checked.
func (pol *tabularPolicy) refusesText(text string, n normText) bool {
	if t := strings.TrimSpace(text); len(t) > 1 && (t[0] == '{' || t[0] == '[') {
		var v any
		if json.Unmarshal([]byte(t), &v) == nil {
			return pol.refusesLeaves(v)
		}
	}
	return pol.refuses(n)
}

func (pol *tabularPolicy) refusesLeaves(v any) bool {
	switch x := v.(type) {
	case string:
		if strings.TrimSpace(x) == "" {
			return false
		}
		return pol.refuses(normalizeSource(x))
	case []any:
		for _, e := range x {
			if pol.refusesLeaves(e) {
				return true
			}
		}
	case map[string]any:
		for _, e := range x {
			if pol.refusesLeaves(e) {
				return true
			}
		}
	}
	return false
}

// hasRegion and hasSheet look a region up by its canonical form with the
// values the case knows read as tokens, and by its form with only tokens read
// as placeholders: the case's known values grow between the registration and a
// later check, the rendered text does not. Both are exact hashes.
func (pol *tabularPolicy) hasRegion(lines []string, idx []int) bool {
	return typedRegions.has(pol.scope, regionHash(lines, idx, pol.known)) || typedRegions.has(pol.scope, regionHash(lines, idx, nil))
}

func (pol *tabularPolicy) hasSheet(t string, b []sheetLine) bool {
	return typedRegions.has(pol.scope, sheetHash(t, b, pol.known)) || typedRegions.has(pol.scope, sheetHash(t, b, nil))
}

// registerOutput records the projection of text that held registered typed
// regions: the projector may tokenize a header word in them, and the guard
// reads that output again (a tool result, a later request of the same case).
// The output derives only from regions this scope registered, so it is typed.
func (p *Projector) registerOutput(out string) {
	if t := strings.TrimSpace(out); len(t) > 1 && (t[0] == '{' || t[0] == '[') {
		var v any
		if json.Unmarshal([]byte(t), &v) == nil {
			var walk func(any)
			walk = func(x any) {
				switch y := x.(type) {
				case string:
					p.RegisterTypedText(y)
				case []any:
					for _, e := range y {
						walk(e)
					}
				case map[string]any:
					for _, e := range y {
						walk(e)
					}
				}
			}
			walk(v)
			return
		}
	}
	p.RegisterTypedText(out)
}

// addChain registers every line-prefix of a region; the whole region carries
// its byte size, the prefixes only the entry overhead.
func addChain(scope string, chain [][32]byte, size int) {
	for i := len(chain) - 2; i >= 0; i-- {
		typedRegions.add(scope, chain[i], 0)
	}
	typedRegions.add(scope, chain[len(chain)-1], size)
}
