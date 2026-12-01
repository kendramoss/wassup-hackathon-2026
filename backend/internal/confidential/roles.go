package confidential

import (
	"fmt"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// roleQualifiers is the closed set of words that may precede an existing role
// in one label ("Primary Supplier"). One qualifier only, never alone.
var roleQualifiers = map[string]bool{"primary": true, "secondary": true, "alternate": true, "alternative": true, "backup": true}

// roleKey is the one label grammar of the role vocabularies: case and the
// outer quotes are ignored, one leading qualifier word is dropped and
// separators are removed.
func roleKey(label string) string {
	key := strings.ToLower(strings.Trim(label, " \t\r\n\"'"))
	if words := strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(key)); len(words) > 1 && roleQualifiers[words[0]] {
		key = strings.Join(words[1:], "")
	}
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(key)
}

// tablePartyRole is partyRole plus the two ordinary business labels that mean
// a party only as a whole table column: exactly "Partner" (a company) and
// exactly "Liaison" (a person contact), with the same qualifier, quote and
// "name" handling, and a bare "Name" column (a person). They are not part of partyRole: a narrative "partner:" cue,
// a compound label ("Partner Material", "Partner Country", "Trading Partner")
// and the descriptor disambiguator never read them as a party.
func tablePartyRole(label string) (Class, bool) {
	if c, ok := partyRole(label); ok {
		return c, true
	}
	if roleKey(label) == "name" {
		return ClassPerson, true
	}
	switch strings.TrimSuffix(roleKey(label), "name") {
	case "partner":
		return ClassCompany, true
	case "liaison":
		return ClassPerson, true
	}
	return mergedPartyHeader(label)
}

// mergedPartyHeader reads a table header that a layout (typically OCR) has
// merged from neighbouring party columns: two to four words, every word a
// party word, an ordinary column word or an origin word, with BOTH a company
// word and a person word ("Supplier Contact Country"). The merged column is
// protected whole as a company, which also covers values with digits; the
// origin words inside the merged cell are protected with it (a documented
// loss). It is a table-header policy only: partyRole, the compound rule and
// every narrative cue keep rejecting such a label.
func mergedPartyHeader(label string) (Class, bool) {
	key := strings.ToLower(strings.Trim(label, " \t\r\n\"'"))
	words := strings.FieldsFunc(key, func(r rune) bool { return r == ' ' || r == '_' || r == '-' || r == '/' || r == '\t' })
	if len(words) < 2 || len(words) > 4 {
		return "", false
	}
	company, person := false, false
	for _, w := range words {
		if c, ok := partyRole(w); ok {
			if c == ClassCompany {
				company = true
			} else {
				person = true
			}
			continue
		}
		switch w {
		case "country", "origin", "coo", "made", "in", "source":
			continue
		}
		if !compoundFiller[w] {
			return "", false
		}
	}
	if company && person {
		return ClassCompany, true
	}
	return "", false
}

// partyRole is shared by table headers and the descriptor disambiguator. A
// generic "name" or a product/material/origin heading is not a party role.
func partyRole(label string) (Class, bool) {
	key := roleKey(label)
	switch key {
	case "contact", "contactname", "person", "personname", "fullname", "suppliercontact",
		"representative", "requester", "applicant", "submitter", "signatory", "signer",
		"recipient", "sender", "attention", "attn", "author", "owner", "manager", "preparedby", "signedby",
		"approvedby", "checkedby", "reviewedby", "issuedby", "engineer", "inspector":
		return ClassPerson, true
	}
	switch strings.TrimSuffix(key, "name") {
	case "supplier", "vendor", "buyer", "seller", "manufacturer", "customer", "company",
		"exporter", "importer", "consignee", "shipper",
		"soldto", "shipto", "billto", "notifyparty", "importerofrecord":
		return ClassCompany, true
	}
	return compoundPartyRole(label)
}

// compoundFiller is the closed set of ordinary column words that may stand
// beside a party word in one label ("Process Supplier", "Item / Vendor"): a
// printed table whose layout merged two neighbouring columns reads this way.
// Words that mean an origin never qualify, so "Supplier Country" is not a
// party column.
var compoundFiller = func() map[string]bool {
	m := map[string]bool{"name": true}
	for k := range columnLabels {
		if !strings.Contains(k, " ") {
			m[k] = true
		}
	}
	for _, w := range []string{"origin", "country", "coo", "made", "in", "source", "edition", "hts", "hs", "tariff", "duty", "rate"} {
		delete(m, w)
	}
	return m
}()

// compoundPartyRole reads a two or three word label made of exactly one kind
// of party word and ordinary column words.
func compoundPartyRole(label string) (Class, bool) {
	key := strings.ToLower(strings.Trim(label, " \t\r\n\"'"))
	words := strings.FieldsFunc(key, func(r rune) bool { return r == ' ' || r == '_' || r == '-' || r == '/' || r == '\t' })
	if len(words) < 2 || len(words) > 3 {
		return "", false
	}
	var cls Class
	found := false
	for _, w := range words {
		if c, ok := partyRole(w); ok {
			if found && c != cls {
				return "", false
			}
			cls, found = c, true
			continue
		}
		if !compoundFiller[w] {
			return "", false
		}
	}
	return cls, found
}

var reRoleTail = regexp.MustCompile(`(?i)([a-z][a-z _-]{0,48})["']?[ \t]*[:=][ \t\r\n]*["'(\[]?[ \t]*["']?[ \t]*$`)

func partyRoleBefore(text string, start int) (Class, bool) {
	// A cue is local to the value, not an arbitrary role elsewhere in a file.
	lo := start - 128
	if lo < 0 {
		lo = 0
	}
	m := reRoleTail.FindStringSubmatch(text[lo:start])
	if m == nil {
		return "", false
	}
	return partyRole(m[1])
}

func labelledRoles(text string) []nspan {
	var spans []nspan
	for _, value := range delimitedCells(text) {
		if !nameShaped(value.text) && !declaredDescriptor(value.text) {
			continue
		}
		if c, ok := partyRoleBefore(text, value.start); ok {
			spans = append(spans, nspan{s: value.start, e: value.start + len(value.text), class: c, strong: true})
		}
	}
	return spans
}

// cellBoundary is the common grammar for NER cells and descriptor edges.
// Apostrophes inside a word are name characters, not quotation delimiters.
func cellBoundary(text string, i int) bool {
	if text[i] == '\'' {
		if i > 0 && i+1 < len(text) {
			before, _ := utf8.DecodeLastRuneInString(text[:i])
			after, _ := utf8.DecodeRuneInString(text[i+1:])
			if unicode.IsLetter(before) && unicode.IsLetter(after) {
				return false
			}
		}
		return true
	}
	return strings.IndexByte(",;|\n\r\t\":[]{}()=<>", text[i]) >= 0
}

func tableCells(line string, sep byte) []atomSpan {
	var cells []atomSpan
	start, inQ := 0, false
	for i := 0; i <= len(line); i++ {
		if i < len(line) && line[i] == '"' {
			inQ = !inQ
		}
		if i < len(line) && (line[i] != sep || inQ || sep == ',' && suffixOnlyField(line[i+1:])) {
			continue
		}
		cells = append(cells, atomSpan{start, i})
		start = i + 1
	}
	return cells
}

var (
	reHTMLRow  = regexp.MustCompile(`(?is)<tr\b[^>]*>(.*?)</tr\s*>`)
	reHTMLCell = regexp.MustCompile(`(?is)<t([dh])\b([^>]*)>(.*?)</t[dh]\s*>`)
)

// htmlRoles maps simple HTML tables (one td/th per column) by their header
// row. A table with colspan/rowspan has no reliable column index, so it is
// left to the recognizer rather than guessed.
func htmlRoles(t string) []nspan {
	if !strings.Contains(strings.ToLower(t), "<tr") {
		return nil
	}
	var out []nspan
	var roles map[int]Class
	for _, row := range reHTMLRow.FindAllStringSubmatchIndex(t, -1) {
		body := t[row[2]:row[3]]
		cs := reHTMLCell.FindAllStringSubmatchIndex(body, -1)
		if len(cs) == 0 {
			continue
		}
		merged := false
		for _, c := range cs {
			if a := strings.ToLower(body[c[4]:c[5]]); strings.Contains(a, "colspan") || strings.Contains(a, "rowspan") {
				merged = true
			}
		}
		if merged {
			roles = nil
			continue
		}
		if body[cs[0][2]:cs[0][3]] == "h" || roles == nil {
			next := map[int]Class{}
			for i, c := range cs {
				if cls, ok := tablePartyRole(body[c[6]:c[7]]); ok {
					next[i] = cls
				}
			}
			roles = next
			continue
		}
		for i, c := range cs {
			cls, ok := roles[i]
			if !ok {
				continue
			}
			raw := body[c[6]:c[7]]
			v := strings.TrimSpace(raw)
			_, isCountry := domain.KnownCountry(v)
			if v == "" || isCountry || strings.ContainsAny(v, "<>") || !hasLetter(v) || (cls != ClassCompany && digitCount(v) != 0) {
				continue
			}
			off := row[2] + c[6] + strings.Index(raw, v)
			out = append(out, nspan{s: off, e: off + len(v), class: cls, strong: true})
		}
	}
	return out
}

var (
	reOCRWrapper = regexp.MustCompile(`^=== FILE (\d{1,3}) PAGE (\d{1,4}) ===$`)
	reOCRLine    = regexp.MustCompile(`^L\d{1,4}: `)
	// A sheet wrapper is a table boundary too: where the text is not read as
	// sheet blocks (a JSON string, a numbered paragraph) the rows of a later
	// sheet or table must not inherit the party columns of an earlier one.
	reOCRSheetWrapper = regexp.MustCompile(`^=== FILE \d{1,3} SHEET \d{1,3} ===$`)
)

// ErrUnsupportedContinuation: a page continues the party columns of the page
// before it in the same file, but its first table row cannot be aligned to
// them. It is a refusal before any send, never a silent fallback to the
// recognizer; callers treat it like ErrAmbiguousEntity.
var ErrUnsupportedContinuation = fmt.Errorf("%w: a continued table page cannot be aligned to its party columns", ErrAmbiguousEntity)

// ocrRoles reads the layout text media.OCR produces: "=== FILE n PAGE m ==="
// page markers, "L<k>: " row prefixes and " | " between cells. A row whose
// cells are all column labels and at least one is a party role is a header
// for the rows below it. A page marker ends the table; a line outside the
// dialect or a one-cell line does not. Rows before a header get no column
// role, and an unknown wrapper never becomes an exemption: it only stops role
// inheritance.
//
// One exception, protection only: the party columns of the latest page of the
// SAME file that had them are carried, through pages with no table row and
// missing page numbers, to the next page whose first table row is not a
// header (no party label, not all ordinary column labels). EVERY row of that
// page up to its next header must keep the cell count and hold no country and
// no letterless value in a carried party column; otherwise the text is refused
// (ErrUnsupportedContinuation). A different file, a page number that does not
// advance or a new header drops the carry. A carried column only ever adds
// spans; it never exempts a cell.
func ocrRoles(t string, inv *Inventory, taint *tableTaint) ([]nspan, error) {
	if !reOCRLine.MatchString(t) && !strings.Contains(t, "\nL") {
		return nil, nil
	}
	var out []nspan
	var tainted []bool
	if taint != nil {
		tainted = taintedLines(strings.SplitAfter(t, "\n"), false, true)
	}
	lineNo := -1
	var roles, carry map[int]Class
	width, carryWidth := 0, 0
	file, page := -1, -1
	pending, carried, first := false, false, false
	singleOnly := false
	pos := 0
	for _, line := range strings.SplitAfter(t, "\n") {
		lineNo++
		start := pos
		pos += len(line)
		body := strings.TrimRight(line, "\r\n")
		if m := reOCRWrapper.FindStringSubmatch(body); m != nil {
			f, _ := strconv.Atoi(m[1])
			p, _ := strconv.Atoi(m[2])
			var next map[int]Class
			nextWidth := 0
			if f == file && p > page {
				switch {
				case roles != nil:
					next, nextWidth = roles, width
				case pending && carry != nil:
					next, nextWidth = carry, carryWidth
				}
			}
			carry, carryWidth, pending, carried = next, nextWidth, next != nil, false
			singleOnly = false
			roles, file, page = nil, f, p
			continue
		}
		if reOCRSheetWrapper.MatchString(body) {
			roles, carry, pending, carried, width, carryWidth = nil, nil, false, false, 0, 0
			file, page = -1, -1
			continue
		}
		prefix := reOCRLine.FindString(body)
		if prefix == "" {
			// Not a table line (a wrapped note, a blank line, text the
			// preparer appended): not a trusted end of the table either.
			continue
		}
		content := body[len(prefix):]
		cells := tableCells(content, '|')
		if tainted != nil && tainted[lineNo] {
			out = append(out, taintSpans(content, cells, start+len(prefix), inv, taint)...)
		}
		if singleOnly && len(cells) >= 2 {
			// Roles from one-cell lines alone (a title) do not carry into a
			// real multi-column table.
			roles, width, singleOnly = nil, 0, false
		}
		header, allLabels := map[int]Class{}, true
		for i, c := range cells {
			label := content[c.s:c.e]
			if cl, ok := tablePartyRole(label); ok {
				header[i] = cl
			}
			if !headerCell(label) {
				allLabels = false
			}
		}
		if len(cells) >= 2 {
			isHeader := len(header) > 0 || knownColumnHeader(content, cells)
			if pending {
				pending, first = false, true
				if isHeader {
					carry = nil
				} else {
					roles, width, carried = carry, carryWidth, true
				}
			}
			if carried {
				switch {
				case isHeader:
					carried = false
				case !alignedContinuation(content, cells, carry, carryWidth, first):
					return nil, ErrUnsupportedContinuation
				}
				first = false
			}
		}
		// Same transition as spreadsheet blocks: a party label cell alone
		// ADDS its column to the protected ones, whatever the neighbouring
		// cells hold; no row removes a column. Only a page or file wrapper
		// does, never a single-cell line (a subtotal, a wrapped note).
		// A party header ROW in any other form (Vendor Details, Approved
		// Supplier, Supplier 1) protects every party column of the row, as in
		// the typed path, whatever its position. Data rows never set a role.
		// It never changes isHeader, so the continuation logic is as it was.
		texts := make([]string, len(cells))
		for i, c := range cells {
			texts[i] = content[c.s:c.e]
		}
		definingCols := map[int]bool{}
		if cols, isRow := partyHeaderRow(texts); isRow {
			for _, i := range cols {
				definingCols[i] = true
				if _, set := header[i]; !set {
					cl, _ := partyHeaderRole(texts[i])
					if cl == "" {
						cl = ClassCompany
					}
					header[i] = cl
				}
			}
		}
		candidate := len(header) > 0
		if candidate {
			if roles == nil {
				roles = map[int]Class{}
				singleOnly = len(cells) == 1
			} else if len(cells) != 1 {
				singleOnly = false
			}
			width = len(cells)
			for col, cl := range header {
				mergeRole(roles, col, cl)
			}
		}
		for col, field := range cells {
			c, ok := roles[col]
			if !ok {
				continue
			}
			raw := content[field.s:field.e]
			if candidate {
				// The defining party label is never a value; ordinary label
				// words are exempt only in a row that reads as labels
				// throughout (a proven header).
				if _, party := tablePartyRole(raw); party || definingCols[col] || allLabels && columnLabel(raw) {
					continue
				}
			}
			if v, ok := roleCellValue(raw, c); ok {
				off := start + len(prefix) + field.s + strings.Index(raw, v)
				out = append(out, nspan{s: off, e: off + len(v), class: c, strong: true})
			}
		}
	}
	return out, nil
}

// alignedContinuation reports whether one row of a continuation page is
// consistent with the carried table: the same cell count, and in every carried
// party column no known country and no value without a letter. The first row
// of the page is also refused when every cell is one bare word, which is how
// an unknown new header reads. Letters and a name shape prove nothing: a
// same-width layout whose party column moved to another position with a
// non-country name is NOT detected (a stated support boundary).
func alignedContinuation(content string, cells []atomSpan, carry map[int]Class, width int, first bool) bool {
	if len(cells) != width {
		return false
	}
	bare := true
	for _, c := range cells {
		v := strings.TrimSpace(content[c.s:c.e])
		if v == "(blank)" || v == "[unclear]" || v == "" {
			continue
		}
		if strings.ContainsAny(v, " \t") || digitCount(v) != 0 || !hasLetter(v) {
			bare = false
		}
	}
	if first && bare {
		return false
	}
	for col := range carry {
		v := strings.TrimSpace(content[cells[col].s:cells[col].e])
		if v == "" || v == "(blank)" || v == "[unclear]" {
			continue
		}
		if _, isCountry := domain.KnownCountry(v); isCountry || !hasLetter(v) {
			return false
		}
	}
	return true
}

// columnLabels is the closed vocabulary of ordinary BOM/spec column labels. A
// row made ONLY of these starts a new non-party table. Short arbitrary words
// are not enough (a supplier or part name is also a short word), so a row of
// private data can never clear a party column by looking like a header.
var columnLabels = map[string]bool{
	"part": true, "part name": true, "part number": true, "part no": true, "item": true, "item no": true, "no": true, "number": true,
	"name": true, "component": true, "component name": true, "description": true, "product": true, "line": true, "ref": true, "sku": true,
	"material": true, "materials": true, "composition": true, "content": true, "fibre": true, "fiber": true,
	"origin": true, "country": true, "country of origin": true, "coo": true, "made in": true, "source": true,
	"qty": true, "quantity": true, "unit": true, "units": true, "uom": true, "unit of measure": true, "pcs": true,
	"unit cost": true, "unit cost usd": true, "unit price": true, "cost": true, "price": true, "amount": true, "value": true, "currency": true, "total": true,
	"hts": true, "hts code": true, "hs": true, "hs code": true, "tariff": true, "tariff code": true, "edition": true, "duty": true, "rate": true,
	"plant": true, "process": true, "operation": true, "group": true, "type": true, "step": true, "weight": true, "kg": true, "notes": true, "remarks": true,
}

// columnLabelKey canonicalises one column label: case is ignored and spaces,
// "_", "-", "." ":" and parentheses are format marks that become single
// spaces. Anything else (a digit, a non-ASCII letter, a symbol, "/", "#") is
// content, not format, and rejects the label: it is never dropped to make the
// text look like a known label.
func columnLabelKey(s string) (string, bool) {
	var b strings.Builder
	space := true
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			if r < 'a' {
				r += 'a' - 'A'
			}
			b.WriteRune(r)
			space = false
		case r == ' ' || r == '\t' || r == '_' || r == '-' || r == '.' || r == ':' || r == '(' || r == ')':
			if !space {
				b.WriteByte(' ')
				space = true
			}
		default:
			return "", false
		}
	}
	return strings.TrimSpace(b.String()), true
}

// columnLabel reports whether a cell is one known label, or labels joined by
// "/" ("Item / Description").
func columnLabel(cell string) bool {
	for _, part := range strings.Split(cell, "/") {
		k, ok := columnLabelKey(part)
		if !ok || !columnLabels[k] {
			return false
		}
	}
	return true
}

// knownColumnHeader reports whether every cell of a row is an ordinary column
// label (and there are at least two).
func knownColumnHeader(content string, cells []atomSpan) bool {
	if len(cells) < 2 {
		return false
	}
	for _, c := range cells {
		if cell := content[c.s:c.e]; cell != "(blank)" && !columnLabel(cell) {
			return false
		}
	}
	return true
}

// tableTaint carries what the taint rule needs beyond the text: the registered
// process ids. A nil taint leaves ocrRoles as the typed path's guard re-scan
// has always used it.
type tableTaint struct{ groups map[string]bool }

// tableRegion is a maximal run of table lines plus the one-cell lines directly
// before it (since the last blank line or wrapper): the indexes of its lines,
// in order, and whether any cell of it holds a party word.
type tableRegion struct {
	lines []int
	stem  bool
}

// tableRegions splits lines into table regions. With anyLine every non-blank
// line counts, with or without the row prefix (the raw fallback's text); else
// only "L<k>: " lines count and other lines are transparent.
func tableRegions(lines []string, anyLine bool) []tableRegion {
	var out []tableRegion
	var pre, run []int
	stem := false
	flush := func() {
		if len(pre)+len(run) > 0 {
			out = append(out, tableRegion{lines: append(append([]int{}, pre...), run...), stem: stem})
		}
		pre, run, stem = nil, nil, false
	}
	for i, line := range lines {
		body := strings.TrimRight(line, "\r\n")
		if reOCRWrapper.MatchString(body) || reOCRSheetWrapper.MatchString(body) || strings.TrimSpace(body) == "" {
			flush()
			continue
		}
		prefix := reOCRLine.FindString(body)
		if prefix == "" && !anyLine {
			continue
		}
		content := body[len(prefix):]
		cells := tableCells(content, '|')
		lineStem := false
		for _, c := range cells {
			lineStem = lineStem || stemCell(content[c.s:c.e])
		}
		if len(cells) >= 2 {
			run = append(run, i)
			stem = stem || lineStem
			continue
		}
		if len(run) > 0 {
			flush()
		}
		pre = append(pre, i)
		stem = stem || lineStem
	}
	flush()
	return out
}

// taintedLines marks, per line, whether the line belongs to a tainted table
// region: a region with a party word anywhere in it (a header, a data cell, a
// title), whatever the cell is. No header or position is read. With anyLine
// every non-blank line counts, with or without the row prefix (the raw
// fallback's text). A region that this process rendered itself from typed
// tables (RegisterTypedText) is exempt: its provenance is proven in-process,
// and nothing in the text can claim it.
func taintedLines(lines []string, anyLine bool, exemptTyped bool) []bool {
	out := make([]bool, len(lines))
	for _, rg := range tableRegions(lines, anyLine) {
		if !rg.stem {
			continue
		}
		if exemptTyped && typedRegions.has(regionSig(lines, rg.lines)) {
			continue
		}

		for _, i := range rg.lines {
			out[i] = true
		}
	}
	return out
}

// taintSpans tokenizes every cell of a tainted region line except a label of
// the known header vocabulary and a value a closed domain validates (country,
// number, quantity, money, percent, date, unit, HTS code, edition, a registered
// process id) that no private entity of the case spells. Parts, descriptions
// and unknown words are free text and are tokenized: the cost of not reading
// headers.
func taintSpans(content string, cells []atomSpan, base int, inv *Inventory, taint *tableTaint) []nspan {
	var out []nspan
	for _, c := range cells {
		raw := content[c.s:c.e]
		v := strings.TrimSpace(raw)
		if blankCell(v) || v == "[unclear]" || columnLabel(v) {
			continue
		}
		if _, party := tablePartyRole(v); party {
			continue
		}
		if closedValue(v, taint) && (inv == nil || !inv.Contains(v)) {
			continue
		}
		pos := 0
		for _, loc := range append(TokenPattern.FindAllStringIndex(raw, -1), []int{len(raw), len(raw)}) {
			segStart := pos
			seg := raw[segStart:loc[0]]
			pos = loc[1]
			sv := strings.TrimSpace(seg)
			if sv == "" || !hasLetter(sv) {
				continue
			}
			off := base + c.s + segStart + strings.Index(seg, sv)
			out = append(out, nspan{s: off, e: off + len(sv), class: ClassCompany, strong: true})
		}
	}
	return out
}

// closedValue reports whether a cell is a value of a closed domain.
func closedValue(v string, taint *tableTaint) bool {
	if hasToken(v) {
		return false
	}
	return validTyped(FieldCountry, v) || validTyped(FieldHTS, v) || validTyped(FieldEdition, v) || validTyped(FieldValueUnit, v) ||
		plainNumber.MatchString(v) || rePercentCell.MatchString(v) || reDateCell.MatchString(v) ||
		units[strings.ToLower(strings.Trim(v, ". "))] || taint != nil && taint.groups[strings.ToLower(v)]
}
