package confidential

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Document table rows are the typed form of a parsed spreadsheet or printed
// table. The server parsed them from the uploaded bytes; nothing in a row says
// what is public. A cell is kept only when its value validates in a closed
// domain for the role its column header has on this very projection, and every
// other cell goes through the ordinary detector. Roles are always derived again
// from the header cells themselves (a stored role would add nothing), so a
// forged row can only name a domain value or add protection.

// Row kinds. The empty kind is a data or header row.
const (
	DocData    = ""
	DocText    = "text"    // a plain line (a title, a note): ordinary detector
	DocTitle   = "title"   // a sheet title: ordinary detector
	DocColumns = "columns" // COLUMNS: structural, validated by shape
	DocMerge   = "merge"   // MERGE: structural, validated by shape
	DocCarry   = "carry"   // header cells of an earlier page; never rendered
	DocRaw     = "raw"     // legacy text of a file, projected as it always was
	DocBreak   = "break"   // a table boundary the projection found; input breaks are ignored and derived again
)

// DocRow is one row of a document table.
type DocRow struct {
	Row   int
	Kind  string
	Cells []string
	Span  []int
	Text  string
}

type colKind int

const (
	colFree colKind = iota
	colParty
	colCountry
	colHTS
	colEdition
	colQty
	colUnit
	colMoney
	colProcess
)

type colRole struct {
	kind  colKind
	class Class
}

var (
	reDocColumns = regexp.MustCompile(`^[A-Z]{1,3}(?: \| [A-Z]{1,3}){0,255}$`)
	reDocMerge   = regexp.MustCompile(`^[A-Z]{1,3}\d{1,8}:[A-Z]{1,3}\d{1,8}$`)
	reHeaderWord = regexp.MustCompile(`[\p{L}]+`)
)

var typedLabels = map[string]colKind{
	"country": colCountry, "country of origin": colCountry, "origin": colCountry, "coo": colCountry, "made in": colCountry,
	"hts": colHTS, "hts code": colHTS, "hs": colHTS, "hs code": colHTS, "tariff": colHTS, "tariff code": colHTS,
	"edition": colEdition, "hts edition": colEdition,
	"qty": colQty, "quantity": colQty,
	"unit": colUnit, "units": colUnit, "uom": colUnit, "unit of measure": colUnit,
	"unit cost": colMoney, "unit cost usd": colMoney, "unit price": colMoney, "cost": colMoney, "price": colMoney, "amount": colMoney, "value": colMoney, "total": colMoney,
	"process": colProcess, "operation": colProcess,
}

var headerOriginWords = map[string]bool{"country": true, "origin": true, "coo": true, "made": true, "source": true}

var headerGlue = map[string]bool{"and": true, "of": true, "or": true, "the": true, "in": true, "name": true}

// headerOf reads one header cell. label is true when the cell is made only of
// closed-vocabulary words (a proven label); role is its column role; ambiguous
// is true when a party word and an origin word share one header, which only
// geometry could separate.
func headerOf(cell string) (role colRole, label, known, ambiguous bool) {
	if cl, ok := tablePartyRole(cell); ok {
		origin := false
		for _, w := range reHeaderWord.FindAllString(strings.ToLower(cell), -1) {
			origin = origin || headerOriginWords[w]
		}
		return colRole{colParty, cl}, true, true, origin
	}
	if columnLabel(cell) {
		if k, ok := columnLabelKey(strings.TrimSpace(cell)); ok {
			if kind, typed := typedLabels[k]; typed {
				return colRole{kind: kind}, true, true, false
			}
		}
		return colRole{kind: colFree}, true, true, false
	}
	// A party word anywhere in the header, in any punctuation or conjunction
	// form, protects the column; it is a label only when every word is a
	// closed-vocabulary word.
	words := reHeaderWord.FindAllString(strings.ToLower(cell), -1)
	party, origin, closed := false, false, len(words) > 0
	for _, w := range words {
		if _, ok := partyRole(w); ok {
			party = true
			continue
		}
		switch {
		case headerOriginWords[w]:
			origin = true
		case headerGlue[w], columnLabels[w], compoundFiller[w]:
		default:
			closed = false
		}
	}
	if party || partyHeaderCell(cell) {
		return colRole{colParty, ClassCompany}, closed, true, origin
	}
	return colRole{kind: colFree}, false, false, false
}

// foldHeader is the form every header check reads: NFKC (full-width letters
// fold), format characters such as zero-width spaces removed, whitespace
// folded to single spaces.
func foldHeader(s string) string {
	s = norm.NFKC.String(s)
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// foldCell is a header cell as every header check reads it: the guard's own
// tokens (such as [COMPANY_x]) are not header words, and trailing format
// punctuation is not part of the label.
func foldCell(cell string) string {
	return strings.Trim(foldHeader(TokenPattern.ReplaceAllString(cell, " ")), " .:;*")
}

// confusablePairs lists, for each Latin letter, the non-Latin letters (lower
// case) Unicode confusables map to it, grouped by script: Cyrillic, Greek,
// Armenian and the dotless Latin i. It is a bounded table, not all of Unicode.
var confusablePairs = []struct {
	to   rune
	from string
}{
	{'a', "\u0430\u03b1"}, {'b', "\u0432\u03b2"}, {'c', "\u0441"}, {'d', "\u0501\u03b4"}, {'e', "\u0435\u03b5\u04bd"},
	{'g', "\u0261\u0581"}, {'h', "\u04bb\u043d\u0570"}, {'i', "\u0456\u03b9\u0131\u0269\u04c0"}, {'j', "\u0458\u0237"},
	{'k', "\u043a\u03ba"}, {'l', "\u04cf"}, {'m', "\u043c"}, {'n', "\u03b7\u0578\u057c"}, {'o', "\u043e\u03bf\u0585"},
	{'p', "\u0440\u03c1"}, {'q', "\u051b"}, {'r', "\u0433\u0491"}, {'s', "\u0455\u03c3\u03c2\u057f"}, {'t', "\u0442\u03c4"},
	{'u', "\u0438\u0446\u03c5\u03bc\u057d"}, {'v', "\u0475\u03bd"}, {'w', "\u0448\u0461\u03c9"}, {'x', "\u0445\u03c7"},
	{'y', "\u0443\u03b3"}, {'z', "\u03b6"},
}

var confusables = func() map[rune]rune {
	m := map[rune]rune{}
	for _, p := range confusablePairs {
		for _, r := range p.from {
			if _, dup := m[r]; !dup {
				m[r] = p.to
			}
		}
	}
	return m
}()

// squash is the form party words are read on: NFKC, format characters
// (zero-width, soft hyphen) and combining marks removed, lower case, the
// bounded Cyrillic/Greek/Armenian lookalikes folded to Latin, and every
// character that is not a letter or digit made a word break.
func squash(s string) string {
	s = norm.NFKC.String(s)
	s = norm.NFD.String(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Cf, r), unicode.Is(unicode.Mn, r), unicode.Is(unicode.Me, r):
			continue
		}
		r = unicode.ToLower(r)
		if c, ok := confusables[r]; ok {
			r = c
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// partyStems are the party words. A word that contains one is a party word
// (plurals, "subsupplier").
var partyStems = []string{
	"supplier", "vendor", "manufacturer", "maker", "buyer", "seller", "customer", "company", "exporter", "importer",
	"consignee", "shipper", "soldto", "shipto", "billto", "notifyparty", "contact", "person", "representative",
	"requester", "applicant", "submitter", "signatory", "signer", "recipient", "sender", "attention", "attn",
	"author", "owner", "manager", "preparedby", "signedby", "fullname", "liaison", "partner",
}

// genericLabelWords is the closed list of header filler that may stand beside a
// party word in one header cell.
var genericLabelWords = map[string]bool{
	"name": true, "names": true, "details": true, "detail": true, "info": true, "information": true, "address": true,
	"contact": true, "code": true, "id": true, "no": true, "number": true, "country": true, "origin": true, "tier": true,
	"ref": true, "reference": true, "of": true, "and": true, "the": true, "primary": true, "main": true,
	"s": true, "e": true, "g": true,
}

var reTierN = regexp.MustCompile(`\btier\s+\d+\b`)

func stemWord(w string) bool {
	for _, st := range partyStems {
		if strings.Contains(w, st) {
			return true
		}
	}
	return false
}

// strictStem is a party word spelled without spaces, with at most a "sub"
// prefix and a plural ending: the only shape a word rebuilt from fragments
// ("Sup plier") may take.
func strictStem(w string) bool {
	for _, st := range partyStems {
		for _, form := range []string{st, st + "s", st + "es", "sub" + st, "sub" + st + "s"} {
			if w == form {
				return true
			}
		}
	}
	return false
}

// partyHeaderCell is the one rule every path shares for "this cell is a party
// header": the legacy table-header grammar reads it as a party label, or its
// squashed words hold at least one party word and every word is a party word
// or a generic label word (fragments of one word, "Sup plier", are joined
// first). "Vendor Details", "Suppliers", "Supplier & Contact Country Code" and
// "Vendor (Tier 1)" are party headers; "Contact Spring", "Owner's Manual
// Holder" and "Customer Specific Coating" are not (a word outside the closed
// lists). Position is never used.
func partyHeaderCell(cell string) bool {
	cell = TokenPattern.ReplaceAllString(cell, " ")
	if _, ok := tablePartyRole(foldCell(cell)); ok {
		return true
	}
	words := strings.Fields(reTierN.ReplaceAllString(squash(cell), " tier "))
	n := len(words)
	if n == 0 || n > 16 {
		return false
	}
	// reach[i][k]: words[:i] can be read as units, k says a party word was used.
	reach := make([][2]bool, n+1)
	reach[0][0] = true
	for i := 1; i <= n; i++ {
		for j := i - 1; j >= 0 && i-j <= 12; j-- {
			merged := strings.Join(words[j:i], "")
			var isStem, isGeneric bool
			if i-j == 1 {
				isStem, isGeneric = stemWord(merged), genericLabelWords[merged]
			} else {
				isStem, isGeneric = strictStem(merged), genericLabelWords[merged]
			}
			if !isStem && !isGeneric {
				continue
			}
			for k := 0; k < 2; k++ {
				if reach[j][k] {
					nk := k
					if isStem {
						nk = 1
					}
					reach[i][nk] = true
				}
			}
		}
	}
	return reach[n][1]
}

// partyHeaderRole is the column role a party header cell gives: the legacy
// rules' own role when they read the cell, else company.
func partyHeaderRole(cell string) (Class, bool) {
	if cl, ok := tablePartyRole(foldCell(cell)); ok {
		return cl, true
	}
	if partyHeaderCell(cell) {
		return ClassCompany, true
	}
	return "", false
}

var (
	reDateCell    = regexp.MustCompile(`^(?:\d{4}-\d{2}-\d{2}|\d{1,2}[/.-]\d{1,2}[/.-]\d{2,4})$`)
	rePercentCell = regexp.MustCompile(`^\d+(?:\.\d+)?\s*%$`)
)

// stemCell reports whether a cell holds a party word: a squashed word (its
// lookalikes folded) contains a party stem, or consecutive words join into
// one ("Sup plier", "S u p p l i e r", "sold to"). A stem that only spans
// words by accident ("manufacture roller", "sold together") does not count.
func stemCell(cell string) bool {
	words := strings.Fields(squash(TokenPattern.ReplaceAllString(cell, " ")))
	for _, w := range words {
		if stemWord(w) {
			return true
		}
	}
	for i := range words {
		joined := words[i]
		for j := i + 1; j < len(words) && j-i < 16; j++ {
			joined += words[j]
			if joinedStem(joined, len(words[i]), len(words[j])) {
				return true
			}
		}
	}
	return false
}

// joinedStem reports whether joined words hold a party stem that starts in
// the first word and ends in the last, with nothing before it in the first
// word but "sub" and nothing after it in the last but a plural ending or a
// generic label word.
func joinedStem(joined string, first, last int) bool {
	for _, st := range partyStems {
		for off := 0; ; {
			k := strings.Index(joined[off:], st)
			if k < 0 {
				break
			}
			s := off + k
			e := s + len(st)
			off = s + 1
			if s >= first || e <= len(joined)-last {
				continue
			}
			pre, suf := joined[:s], joined[e:]
			if (pre == "" || pre == "sub") && joinedSuffix(suf) {
				return true
			}
		}
	}
	return false
}

func joinedSuffix(suf string) bool {
	for _, p := range []string{"", "s", "es"} {
		if rest, ok := strings.CutPrefix(suf, p); ok && (rest == "" || genericLabelWords[rest]) {
			return true
		}
	}
	return false
}

// valueCell reports whether a cell is a data value by the existing closed
// validators: a known country, a number, quantity or money, a percent, a date,
// an HTS code or edition, or a unit.
func valueCell(cell string) bool {
	v := strings.TrimSpace(cell)
	if blankCell(v) || hasToken(v) {
		return false
	}
	return validTyped(FieldCountry, v) || validTyped(FieldHTS, v) || validTyped(FieldEdition, v) || validTyped(FieldValueUnit, v) ||
		plainNumber.MatchString(v) || rePercentCell.MatchString(v) || reDateCell.MatchString(v) || units[strings.ToLower(strings.Trim(v, ". "))]
}

// labelCell reports whether a cell is an existing known header label (the
// legacy header vocabulary), or empty.
func labelCell(cell string) bool {
	v := strings.TrimSpace(cell)
	return blankCell(v) || columnLabel(v)
}

// partyHeaderRow decides, from the cells of one row alone, whether the row is a
// party header row, and returns the party columns when it is. A row needs a
// party-word cell and then either a cell with the strict party-header shape
// (partyHeaderCell), or no value cell and every other non-empty cell a known
// header label. A one-cell row is a header when its cell has the strict shape,
// or is short, carries a party word and is not a value ("Supplier 1"). A row
// with a value cell and no strict shape is data and never sets a role.
func partyHeaderRow(cells []string) (cols []int, header bool) {
	strict, hasValue := false, false
	var stems []int
	nonEmpty := 0
	for i, c := range cells {
		if !blankCell(c) {
			nonEmpty++
		}
		if valueCell(c) {
			hasValue = true
		}
		if stemCell(c) {
			stems = append(stems, i)
			if partyHeaderCell(c) {
				strict = true
			}
		}
	}
	if len(stems) == 0 {
		return nil, false
	}
	switch {
	case strict:
		return stems, true
	case nonEmpty <= 1:
		c := cells[stems[0]]
		// "Supplier: Jordan Steel" is a labelled value, not a header.
		if headerCell(c) && !valueCell(c) && !strings.ContainsAny(strings.TrimRight(strings.TrimSpace(c), " :"), ":=") {
			return stems, true
		}
		return nil, false
	case !hasValue:
		for i, c := range cells {
			isStem := false
			for _, s := range stems {
				isStem = isStem || s == i
			}
			if !isStem && !labelCell(c) {
				return nil, false
			}
		}
		return stems, true
	}
	return nil, false
}

// rawUnsafe reports whether legacy text (a file whose columns could not be
// separated) must be refused. AMENDMENT 3: a tabular line with a party word, or
// a one-cell line within three lines before one, refuses the document; no
// header or region is read. The earlier line rules stand as well: on any line a
// party header row the legacy column rules do not read themselves, or an
// ambiguous row (a party-word cell, no value cell, no header reading),
// refuses.
func rawUnsafe(text string) bool {
	if rawTabularParty(text) {
		return true
	}
	for _, line := range strings.Split(text, "\n") {
		content := strings.TrimRight(line, "\r")
		if loc := reOCRLine.FindStringIndex(content); loc != nil {
			content = content[loc[1]:]
		}
		cells := strings.Split(foldHeader(content), "|")
		cols, header := partyHeaderRow(cells)
		if header {
			for _, i := range cols {
				if _, legacy := tablePartyRole(strings.Trim(strings.TrimSpace(cells[i]), " .:;*")); !legacy {
					return true
				}
			}
			continue
		}
		hasStem, hasValue := false, false
		for _, c := range cells {
			hasStem = hasStem || stemCell(c)
			hasValue = hasValue || valueCell(c)
		}
		if hasStem && !hasValue {
			return true
		}
	}
	return false
}

func blankCell(s string) bool {
	v := strings.TrimSpace(s)
	return v == "" || v == "(blank)"
}

func hasToken(s string) bool { return TokenPattern.MatchString(s) }

// DocRows projects the rows of one sheet or page. It returns the projected
// rows and the fixed reasons the projection had to report. Column roles are
// sticky: a party column stays protected through blank rows, unknown headers
// and new tables until a canonical non-party header relabels it.
func (p *Projector) DocRows(rows []DocRow) ([]DocRow, []string, error) {
	var roles []colRole
	var cols []int
	var merges []mergeBox
	var reasons []string
	prevRow := 0
	note := func(r string) {
		for _, x := range reasons {
			if x == r {
				return
			}
		}
		reasons = append(reasons, r)
	}
	out := make([]DocRow, 0, len(rows))
	for _, r := range rows {
		o := DocRow{Row: r.Row, Kind: r.Kind}
		switch r.Kind {
		case DocRaw, DocText, DocTitle:
			if r.Kind == DocRaw && rawTabularParty(r.Text) {
				kept, dropped, ok := dropPartyDetails(r.Text)
				if !ok || !dropped || rawTabularParty(kept) {
					return nil, nil, ErrTabularParty
				}
				r.Text = kept
			}
			if r.Kind == DocRaw && rawUnsafe(r.Text) {
				return nil, nil, ErrAmbiguousEntity
			}
			s, err := p.text(FieldFree, r.Text, r.Kind == DocRaw)
			if err != nil {
				return nil, nil, err
			}
			o.Text = s
		case DocColumns:
			if !reDocColumns.MatchString(r.Text) {
				return nil, nil, ErrAmbiguousEntity
			}
			cols = cols[:0]
			for _, c := range strings.Split(r.Text, " | ") {
				cols = append(cols, columnNumber(c))
			}
			o.Text = r.Text
		case DocMerge:
			if !reDocMerge.MatchString(r.Text) {
				return nil, nil, ErrAmbiguousEntity
			}
			if m := reMergeRange.FindStringSubmatch(r.Text); m != nil {
				r1, _ := strconv.Atoi(m[2])
				r2, _ := strconv.Atoi(m[4])
				merges = append(merges, mergeBox{r1, columnNumber(m[1]), r2, columnNumber(m[3])})
			}
			o.Text = r.Text
		case DocBreak:
			continue
		case DocCarry, DocData:
			// A header may relabel a party column only after a blank row: a
			// private value can equal a label word, and nothing but a gap in
			// the sheet marks a new table.
			boundary := r.Kind == DocData && r.Row > prevRow+1
			cells, released, err := p.docRow(r, &roles, cols, merges, boundary, note)
			if err != nil {
				return nil, nil, err
			}
			if r.Kind == DocData {
				prevRow = r.Row
			}
			if released && r.Kind == DocData && (len(out) == 0 || out[len(out)-1].Kind != DocBreak) {
				out = append(out, DocRow{Kind: DocBreak})
			}
			o.Cells, o.Span = cells, r.Span
		default:
			return nil, nil, ErrAmbiguousEntity
		}
		out = append(out, o)
	}
	return out, reasons, nil
}

// docRow handles one header, carry or data row. released reports that a
// header relabelled a party column with a canonical non-party label, which
// starts a new table for the text the model reads.
func (p *Projector) docRow(r DocRow, roles *[]colRole, cols []int, merges []mergeBox, boundary bool, note func(string)) ([]string, bool, error) {
	released := false
	isHeader := len(r.Span) == 0 && p.headerRow(r.Cells)
	out := make([]string, len(r.Cells))
	deferred := make([]bool, len(r.Cells))
	if isHeader {
		inherited := map[int]Class{}
		for i, c := range r.Cells {
			if blankCell(c) {
				header := map[int]Class{}
				for j, rc := range *roles {
					if rc.kind == colParty {
						header[j] = rc.class
					}
				}
				for j, cc := range r.Cells {
					if cl, ok := tablePartyRole(cc); ok {
						header[j] = cl
					}
				}
				if cl, ok := mergedRole(header, cols, merges, r.Row, i); ok {
					inherited[i] = cl
				}
			}
		}
		for len(*roles) < len(r.Cells) {
			*roles = append(*roles, colRole{})
		}
		held := make([]bool, len(r.Cells))
		for i, c := range r.Cells {
			role, label, known, ambiguous := headerOf(c)
			if cl, ok := inherited[i]; ok && blankCell(c) {
				role, known = colRole{colParty, cl}, true
			}
			if ambiguous {
				note("ambiguous_party_region")
			}
			cur := (*roles)[i]
			switch {
			case role.kind == colParty:
				if cur.kind != colParty || cur.class != ClassCompany {
					(*roles)[i] = role
				}
			case known:
				if cur.kind == colParty && role.kind != colParty {
					if !boundary {
						held[i] = true
						break
					}
					released = true
				}
				(*roles)[i] = role
			case !blankCell(c) && cur.kind != colParty:
				(*roles)[i] = colRole{kind: colFree}
			}
			if r.Kind == DocCarry {
				continue
			}
			if held[i] {
				// a label word under a protected party column is a value
				v, d, err := p.docCell(c, cur)
				if err != nil {
					return nil, false, err
				}
				out[i], deferred[i] = v, d
				continue
			}
			if label || blankCell(c) {
				out[i] = c
				continue
			}
			out[i], deferred[i] = c, true
		}
		return out, released, p.detectInRow(out, deferred)
	}
	if r.Kind == DocCarry {
		return nil, false, nil
	}
	for i, c := range r.Cells {
		var role colRole
		if i < len(*roles) {
			role = (*roles)[i]
		}
		if i < len(r.Span) && r.Span[i] > 0 {
			note("ambiguous_party_region")
			v, d, err := p.wideCell(c, *roles, i, r.Span[i])
			if err != nil {
				return nil, false, err
			}
			out[i], deferred[i] = v, d
			continue
		}
		v, d, err := p.docCell(c, role)
		if err != nil {
			return nil, false, err
		}
		out[i], deferred[i] = v, d
	}
	return out, false, p.detectInRow(out, deferred)
}

// wideCell validates one data cell whose printed run crosses a column
// boundary and reaches columns i..i+span. The run cannot be told apart by
// column and the detector cannot be trusted with an invented name inside it,
// so the whole run is always tokenized as one value, whichever columns it
// reaches. The class is that of a party column it reaches (a company one in
// preference), and a company otherwise; no typed role ever keeps any of it.
func (p *Projector) wideCell(c string, roles []colRole, i, span int) (string, bool, error) {
	v := strings.TrimSpace(c)
	if blankCell(c) || v == "[unclear]" {
		return c, false, nil
	}
	if hasToken(v) {
		return c, true, nil
	}
	val := strings.Trim(v, `"'`)
	if !hasLetter(val) {
		return c, true, nil
	}
	class := ClassCompany
	var party *colRole
	for j := i; j <= i+span && j < len(roles); j++ {
		if roles[j].kind != colParty {
			continue
		}
		if party == nil || roles[j].class == ClassCompany {
			party = &roles[j]
		}
	}
	if party != nil && (party.class == ClassCompany || digitCount(val) == 0) {
		class = party.class
	}
	t, err := p.Token(class, val)
	return t, false, err
}

// detectInRow runs the ordinary detector over the cells that no closed domain
// validated, in the context of their row: the same cell boundaries the text
// path reads, with every other cell replaced by a neutral filler. A row whose
// cells cannot be told apart by " | " is projected cell by cell instead.
func (p *Projector) detectInRow(cells []string, deferred []bool) error {
	n := 0
	plain := true
	for i, d := range deferred {
		if d {
			n++
			if strings.ContainsAny(cells[i], "|\n\r") {
				plain = false
			}
		}
	}
	if n == 0 {
		return nil
	}
	if plain && n > 0 {
		ctx := make([]string, len(cells))
		for i, c := range cells {
			if deferred[i] {
				ctx[i] = c
			} else {
				ctx[i] = "(blank)"
			}
		}
		// The recognizer reads a name at the very end of a string less surely
		// than inside a row, so the row always ends in a filler cell.
		res, err := p.text(FieldFree, strings.Join(ctx, " | ")+" | (blank)", false)
		if err != nil {
			return err
		}
		if parts := strings.Split(res, " | "); len(parts) == len(cells)+1 {
			for i := range cells {
				if deferred[i] {
					cells[i] = parts[i]
				}
			}
			return nil
		}
	}
	for i := range cells {
		if deferred[i] {
			s, err := p.text(FieldFree, cells[i], false)
			if err != nil {
				return err
			}
			cells[i] = s
		}
	}
	return nil
}

// headerRow reports whether cells read as column labels: at least two proven
// labels and every other non-blank cell short header-shaped text with no
// digit. Whatever the row is, only closed-vocabulary words pass unscanned.
func (p *Projector) headerRow(cells []string) bool {
	labels := 0
	for _, c := range cells {
		if blankCell(c) {
			continue
		}
		if _, label, _, _ := headerOf(c); label {
			labels++
			continue
		}
		if !headerCell(c) || digitCount(c) != 0 || hasToken(c) {
			return false
		}
	}
	return labels >= 2
}

var plainNumber = regexp.MustCompile(`^\d[\d,]*(?:\.\d+)?$`)

// docCell validates one data cell for its column role. It returns the cell
// final when a closed domain validated it (or a party cell was tokenized) and
// deferred=true when the ordinary detector must scan it.
func (p *Projector) docCell(c string, role colRole) (string, bool, error) {
	v := strings.TrimSpace(c)
	if blankCell(c) || v == "[unclear]" {
		return c, false, nil
	}
	if hasToken(v) {
		return c, true, nil
	}
	keep := func(ok bool) (string, bool, error) {
		if ok && !p.inv.Contains(v) {
			return v, false, nil
		}
		return c, true, nil
	}
	switch role.kind {
	case colParty:
		if val, ok := roleCellValue(v, role.class); ok {
			t, err := p.Token(role.class, val)
			return t, false, err
		}
		return c, true, nil
	case colCountry:
		return v, !validTyped(FieldCountry, v), nil
	case colHTS:
		return keep(validTyped(FieldHTS, v))
	case colEdition:
		return keep(validTyped(FieldEdition, v))
	case colQty, colMoney:
		return keep(plainNumber.MatchString(v) || validTyped(FieldValueUnit, v))
	case colUnit:
		return keep(units[strings.ToLower(strings.Trim(v, ". "))])
	case colProcess:
		return keep(p.groups[v])
	}
	return c, true, nil
}
