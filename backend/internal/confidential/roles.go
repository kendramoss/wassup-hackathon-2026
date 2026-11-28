package confidential

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// partyRole is shared by table headers and the descriptor disambiguator. A
// generic "name" or a product/material/origin heading is not a party role.
func partyRole(label string) (Class, bool) {
	key := strings.ToLower(strings.Trim(label, " \t\r\n\"'"))
	key = strings.NewReplacer("_", "", "-", "", " ", "").Replace(key)
	switch key {
	case "contact", "contactname", "person", "personname", "fullname", "suppliercontact",
		"representative", "requester", "applicant", "submitter", "signatory", "signer",
		"recipient", "sender", "attention", "attn", "author", "owner", "manager", "preparedby", "signedby":
		return ClassPerson, true
	}
	switch strings.TrimSuffix(key, "name") {
	case "supplier", "vendor", "buyer", "seller", "manufacturer", "customer", "company",
		"exporter", "importer", "consignee", "shipper":
		return ClassCompany, true
	}
	return "", false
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
	for _, value := range cells(text) {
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
	return strings.IndexByte(",;|\n\r\t\":[]{}()", text[i]) >= 0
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
