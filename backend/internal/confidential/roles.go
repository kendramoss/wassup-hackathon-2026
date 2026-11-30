package confidential

import (
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// roleQualifiers is the closed set of words that may precede an existing role
// in one label ("Primary Supplier"). One qualifier only, never alone.
var roleQualifiers = map[string]bool{"primary": true, "secondary": true, "alternate": true, "alternative": true, "backup": true}

// partyRole is shared by table headers and the descriptor disambiguator. A
// generic "name" or a product/material/origin heading is not a party role.
func partyRole(label string) (Class, bool) {
	key := strings.ToLower(strings.Trim(label, " \t\r\n\"'"))
	if words := strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(key)); len(words) > 1 && roleQualifiers[words[0]] {
		key = strings.Join(words[1:], "")
	}
	key = strings.NewReplacer("_", "", "-", "", " ", "").Replace(key)
	switch key {
	case "contact", "contactname", "person", "personname", "fullname", "suppliercontact",
		"representative", "requester", "applicant", "submitter", "signatory", "signer",
		"recipient", "sender", "attention", "attn", "author", "owner", "manager", "preparedby", "signedby":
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
				if cls, ok := partyRole(body[c[6]:c[7]]); ok {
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
	reOCRWrapper = regexp.MustCompile(`^=== FILE \d{1,3} PAGE \d{1,4} ===$`)
	reOCRLine    = regexp.MustCompile(`^L\d{1,4}: `)
)

// ocrRoles reads the layout text media.OCR produces: "=== FILE n PAGE m ==="
// page markers, "L<k>: " row prefixes and " | " between cells. A row whose
// cells are all column labels and at least one is a party role is a header
// for the rows below it. A page marker ends the table; a line outside the
// dialect or a one-cell line does not. Rows before a header get no column
// role, and an unknown wrapper never becomes an exemption: it only stops role
// inheritance.
func ocrRoles(t string) []nspan {
	if !reOCRLine.MatchString(t) && !strings.Contains(t, "\nL") {
		return nil
	}
	var out []nspan
	var roles map[int]Class
	pos := 0
	for _, line := range strings.SplitAfter(t, "\n") {
		start := pos
		pos += len(line)
		body := strings.TrimRight(line, "\r\n")
		if reOCRWrapper.MatchString(body) {
			roles = nil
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
		header, allLabels := map[int]Class{}, true
		for i, c := range cells {
			label := content[c.s:c.e]
			if cl, ok := partyRole(label); ok {
				header[i] = cl
			}
			if !headerCell(label) {
				allLabels = false
			}
		}
		// Same transition as spreadsheet blocks: a party label cell alone
		// ADDS its column to the protected ones, whatever the neighbouring
		// cells hold; no row removes a column. Only a page or file wrapper
		// does, never a single-cell line (a subtotal, a wrapped note).
		candidate := len(header) > 0
		if candidate {
			if roles == nil {
				roles = map[int]Class{}
			}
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
				if _, party := partyRole(raw); party || allLabels && columnLabel(raw) {
					continue
				}
			}
			if v, ok := roleCellValue(raw, c); ok {
				off := start + len(prefix) + field.s + strings.Index(raw, v)
				out = append(out, nspan{s: off, e: off + len(v), class: c, strong: true})
			}
		}
	}
	return out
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
