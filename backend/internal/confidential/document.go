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
	if party {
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

// squash is the form party stems are matched on: NFKC, format characters
// (zero-width, soft hyphen) removed, combining marks removed, lower case,
// Cyrillic and Greek lookalikes folded to Latin, and every character that is
// not a letter or digit removed, so intra-word spaces and punctuation do not
// hide a word.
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
		}
	}
	return b.String()
}

// partyStems are the party words matched as substrings of the squashed cell,
// so plurals, prefixes ("Subsupplier", "Tier 2 Suppliers") and split words are
// caught. Over-protection is the accepted cost.
var partyStems = []string{
	"supplier", "vendor", "manufacturer", "buyer", "seller", "customer", "company", "exporter", "importer",
	"consignee", "shipper", "soldto", "shipto", "billto", "notifyparty", "contact", "person", "representative",
	"requester", "applicant", "submitter", "signatory", "signer", "recipient", "sender", "attention", "attn",
	"author", "owner", "manager", "preparedby", "signedby", "fullname", "liaison", "partner",
}

func hasPartyStem(cell string) bool {
	q := squash(TokenPattern.ReplaceAllString(cell, " "))
	for _, st := range partyStems {
		if strings.Contains(q, st) {
			return true
		}
	}
	return false
}

// partyHeaderRole is the role the legacy text path gives a table header cell,
// read on the folded form: the legacy rules' own role when they read the cell
// as a party header, else company for any cell that carries a party stem. It
// is the rule the typed path applies (any party word in a header protects its
// column), made robust to word form and lookalike letters. ok is false for
// every other cell.
func partyHeaderRole(cell string) (Class, bool) {
	if cl, ok := tablePartyRole(foldCell(cell)); ok {
		return cl, true
	}
	if hasPartyStem(cell) {
		return ClassCompany, true
	}
	return "", false
}

// partyWordHeader reports whether one cell carries a party word that the
// legacy column rules (as they read the unfolded cell) do not read as a party
// header. Legacy text cannot protect such a column by position, so a raw
// fallback line holding one is refused rather than sent.
func partyWordHeader(cell string) bool {
	if _, ok := partyHeaderRole(cell); !ok {
		return false
	}
	_, legacy := tablePartyRole(strings.Trim(foldHeader(cell), " .:;*"))
	return !legacy
}

// rawUnsafe reports whether legacy text (a file whose columns could not be
// separated) holds a HEADER row with a party-word cell the legacy column rules
// would not protect ("Supplier & Contact Country Code", "Vendor Details",
// "Suppliers"). A header row is the first table line after a page or sheet
// wrapper (or the text start), or a row the legacy header detector reads as
// one. The legacy path would send the names under it, so the file is refused,
// not read as text. A data cell with a party word ("Contact Spring") is not a
// header and is not refused.
func rawUnsafe(text string) bool {
	lead := true
	for _, line := range strings.Split(text, "\n") {
		body := strings.TrimRight(line, "\r")
		if reOCRWrapper.MatchString(body) || reOCRSheetWrapper.MatchString(body) {
			lead = true
			continue
		}
		content := body
		if loc := reOCRLine.FindStringIndex(body); loc != nil {
			content = body[loc[1]:]
		}
		content = foldHeader(content)
		cells := tableCells(content, '|')
		if len(cells) < 2 {
			continue
		}
		isHeader := lead || knownColumnHeader(content, cells)
		if !isHeader {
			for _, c := range cells {
				if _, ok := tablePartyRole(content[c.s:c.e]); ok {
					isHeader = true
					break
				}
			}
		}
		lead = false
		if !isHeader {
			continue
		}
		for _, c := range cells {
			if partyWordHeader(content[c.s:c.e]) {
				return true
			}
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
			if r.Kind == DocRaw && rawUnsafe(r.Text) {
				return nil, nil, ErrAmbiguousEntity
			}
			s, err := p.Text(FieldFree, r.Text)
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
			o.Cells = cells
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
	isHeader := p.headerRow(r.Cells)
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
		v, d, err := p.docCell(c, role)
		if err != nil {
			return nil, false, err
		}
		out[i], deferred[i] = v, d
	}
	return out, false, p.detectInRow(out, deferred)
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
		res, err := p.Text(FieldFree, strings.Join(ctx, " | ")+" | (blank)")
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
			s, err := p.Text(FieldFree, cells[i])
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
