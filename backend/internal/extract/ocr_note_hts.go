package extract

import (
	"regexp"
	"strings"
)

// An HTS number as printed: 8 or 10 digits, with or without the dots.
var (
	reNoteHTSLabel = regexp.MustCompile(`(?i)\bHTS(US)?\b`)
	reNoteHTSCode  = regexp.MustCompile(`^(\d{4}\.\d{2}\.\d{2}(\.\d{2})?|\d{8}(\d{2})?)$`)
)

// OCRNoteHTS reads the product's HTS number from the printed lines above an
// OCR table (#1321), such as a block "Family; HTS code" over
// "small appliances; 8419.89.95", or a line "HTS code: 8419.89.95". Only a
// line labelled HTS, or the line right under one, is read, and only when it
// holds exactly one whole word shaped like an HTS number. A word OCR could not
// read clearly is "[unclear]" and never matches. Different numbers in different
// places give nothing. The caller still checks the number with duty.LiveHTS.
func OCRNoteHTS(ts []TableFact) string {
	found := ""
	for _, t := range ts {
		if t.Source != TableOCR {
			continue
		}
		var notes []string
		for _, r := range t.Rows {
			if r.Kind != RowText {
				break // only the lines above the table
			}
			notes = append(notes, r.Text)
		}
		for i, line := range notes {
			if !reNoteHTSLabel.MatchString(line) {
				continue
			}
			code, n := noteCodes(line)
			if n == 0 && i+1 < len(notes) {
				code, n = noteCodes(notes[i+1])
			}
			if n != 1 {
				continue
			}
			if found != "" && found != code {
				return ""
			}
			found = code
		}
	}
	return found
}

// noteCodes returns the HTS-shaped word of line and how many there are.
func noteCodes(line string) (string, int) {
	code, n := "", 0
	for _, w := range strings.FieldsFunc(line, func(r rune) bool {
		return r == ' ' || r == ';' || r == ',' || r == ':' || r == '\t'
	}) {
		if reNoteHTSCode.MatchString(w) {
			code, n = w, n+1
		}
	}
	return code, n
}
