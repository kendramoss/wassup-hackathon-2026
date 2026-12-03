package confidential

import "strings"

// A check needs the parts, places, values and codes of a table, never who
// supplies them. Rather than refuse a pasted or untyped table whose header
// names a supplier or contact column ("Supplier", "Contact email"), the
// projector leaves those columns out of every row and goes on with the rest
// (ErrTabularParty). Anything else the rule refuses (a party word in a body
// row, a "Supplier: Acme" label over a table, rows that do not line up with
// their header) is still refused, and the result is checked again.

// dropPartyDetails returns text with the party columns of its untyped tables
// left out, and whether any were. ok is false when something the rule
// refuses would remain, so the caller keeps refusing.
func dropPartyDetails(text string) (kept string, dropped, ok bool) {
	lines := strings.SplitAfter(text, "\n")
	body := make([]string, len(lines))
	tab := make([]bool, len(lines))
	for i, l := range lines {
		body[i] = strings.TrimRight(l, "\r\n")
		tab[i] = tabularLine(body[i])
	}
	seen := false
	for a := 0; a < len(lines); {
		if !tab[a] {
			a++
			continue
		}
		b := a
		for b < len(lines) && tab[b] {
			b++
		}
		// A lone line is not a header over rows: nothing to leave out.
		if b-a < 2 {
			return "", false, false
		}
		had, ok := dropPartyColumns(body, a, b)
		// A later table without its own party header may be the rest of the
		// one whose column was left out (a continuation page, a table split
		// by a blank line): its column cannot be told, so refuse.
		if !ok || seen && !had {
			return "", false, false
		}
		seen = seen || had
		for i := a; i < b; i++ {
			if lineHasStem(body[i], true) {
				return "", false, false
			}
		}
		a = b
	}
	if partyTabular(body, nil) {
		return "", false, false
	}
	var out strings.Builder
	for i, l := range lines {
		end := l[len(strings.TrimRight(l, "\r\n")):]
		dropped = dropped || body[i] != l[:len(l)-len(end)]
		out.WriteString(body[i])
		out.WriteString(end)
	}
	return out.String(), dropped, true
}

// dropPartyColumns removes, in place, the party columns named by the header
// line body[a] from the table lines body[a:b]. had reports whether the header
// named any; ok is false when a row has a different number of cells than the
// header.
func dropPartyColumns(body []string, a, b int) (had, ok bool) {
	prefix, head := splitOCRPrefix(body[a])
	d := tableDelimiter(prefix, head)
	cells := strings.Split(head, d)
	var party []bool
	for _, c := range cells {
		p := strings.TrimSpace(c) != "" && partyCell(c)
		party = append(party, p)
		had = had || p
	}
	if !had {
		return false, true
	}
	for i := a; i < b; i++ {
		pre, content := splitOCRPrefix(body[i])
		row := strings.Split(content, d)
		if len(row) != len(cells) {
			return true, false
		}
		var keep []string
		for k, c := range row {
			if !party[k] {
				keep = append(keep, c)
			}
		}
		body[i] = pre + strings.Join(keep, d)
	}
	return true, true
}

func splitOCRPrefix(line string) (string, string) {
	if loc := reOCRLine.FindStringIndex(line); loc != nil {
		return line[:loc[1]], line[loc[1]:]
	}
	return "", line
}

// tableDelimiter is the delimiter a header line's cells are split by: '|' for
// OCR and markdown rows, else the first of tab, ';' and ',' it holds.
func tableDelimiter(prefix, head string) string {
	if prefix != "" {
		return "|"
	}
	for _, d := range []string{"|", "\t", ";", ","} {
		if strings.Contains(head, d) {
			return d
		}
	}
	return ","
}

// jsonText reports whether text is a JSON object or array, whose lines are
// not table rows to edit.
func jsonText(text string) bool {
	t := strings.TrimSpace(text)
	return len(t) > 1 && (t[0] == '{' || t[0] == '[')
}
