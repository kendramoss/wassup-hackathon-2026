package extract

import "strings"

// OCRReject is a table line that was not made a record, kept so nothing the
// engine read is lost silently.
type OCRReject struct {
	File, Page, Row int
	Cells           []string
	Reason          string
}

// Fixed reasons for a refused line.
const (
	RejectFooter         = "single_cell_in_key_column"
	RejectOrphan         = "continuation_without_record"
	RejectRepeatedHeader = "repeated_header"
	RejectOtherTable     = "other_table"
)

// OCRRecordSet is the records of the OCR tables of an upload and the lines
// that were refused as records. Records[0] is the header.
type OCRRecordSet struct {
	Records  [][]string
	Rejected []OCRReject
}

// OCRRecords is ReadOCRRecords without the refused lines.
func OCRRecords(ts []TableFact) [][]string { return ReadOCRRecords(ts).Records }

// ReadOCRRecords joins the printed lines of OCR tables into one record per
// table row. A cell that wraps inside a row prints as extra lines under it: a
// part number split over two lines, a name or a list that runs to a second or
// third line. Those lines carry nothing in the row's key column (the first
// column the header row fills), so they belong to the record above and each of
// their cells is appended to the same column of it.
//
// It reads only which columns of a line are filled, never what a cell says,
// except to recognise a page's repeated header against the header the table
// carried. It reads the first table of the upload and stays inside it: another file, or a page that does not
// carry the table's header, starts a new one. A line it cannot place is
// returned in Rejected, never joined to a neighbour and never dropped: a line
// with text in the key column only (a footer or page number), a wrapped line
// with no record above it on its page, and a repeated header with its own
// wrapped lines.
func ReadOCRRecords(ts []TableFact) OCRRecordSet {
	var set OCRRecordSet
	var recs [][]string
	var file, key int
	started := false
	finish := func() {
		switch {
		case len(recs) == 0:
		case len(set.Records) == 0:
			set.Records = recs
		default:
			// One table is read; the lines of any other are kept, not joined.
			for _, r := range recs {
				set.Rejected = append(set.Rejected, OCRReject{File: file, Cells: r, Reason: RejectOtherTable})
			}
		}
		recs, started = nil, false
	}
	var first []string // the first table's header, which later tables are not compared to
	for _, t := range ts {
		if t.Source != TableOCR {
			continue
		}
		var carry []string
		for _, r := range t.Rows {
			if r.Kind == RowCarry {
				carry = r.Cells
			}
		}
		if started && (t.File != file || carry == nil) {
			finish()
		}
		hasData := false
		for _, r := range t.Rows {
			if r.Kind == RowData && len(r.Cells) > 0 {
				hasData = true
			}
		}
		if !hasData {
			continue
		}
		if started && first != nil && carry != nil && len(carry) != len(first) {
			finish()
		}
		file = t.File
		pageKeyed, skipping := false, false
		for _, r := range t.Rows {
			if r.Kind != RowData || len(r.Cells) == 0 || blankCells(r.Cells) {
				continue
			}
			reject := func(why string) {
				set.Rejected = append(set.Rejected, OCRReject{File: t.File, Page: t.Part, Row: r.Row, Cells: append([]string(nil), r.Cells...), Reason: why})
			}
			if !started {
				key = firstFilled(r.Cells)
				started, first = true, nil
			}
			keyed := key < len(r.Cells) && strings.TrimSpace(r.Cells[key]) != ""
			switch {
			case !keyed && skipping:
				reject(RejectRepeatedHeader)
			case !keyed && pageKeyed && len(recs) > 0:
				recs[len(recs)-1] = appendCells(recs[len(recs)-1], r.Cells)
			case !keyed:
				reject(RejectOrphan)
			case len(recs) > 0 && filled(r.Cells) < 2 && len(recs[0]) > 1:
				skipping = false
				reject(RejectFooter)
			case len(recs) > 0 && !pageKeyed && carry != nil && repeatsHeader(r.Cells, carry, recs[0]):
				pageKeyed, skipping = true, true
				reject(RejectRepeatedHeader)
			default:
				pageKeyed, skipping = true, false
				if len(recs) == 0 {
					first = append([]string(nil), r.Cells...)
				}
				recs = append(recs, append([]string(nil), r.Cells...))
			}
		}
	}
	finish()
	return set
}

func blankCells(c []string) bool { return filled(c) == 0 }

func filled(c []string) int {
	n := 0
	for _, s := range c {
		if strings.TrimSpace(s) != "" {
			n++
		}
	}
	return n
}

func firstFilled(c []string) int {
	for i, s := range c {
		if strings.TrimSpace(s) != "" {
			return i
		}
	}
	return 0
}

// appendCells adds the cells of a wrapped line to the record. A line wider
// than the record widens it, so no cell is dropped.
func appendCells(dst, src []string) []string {
	for len(dst) < len(src) {
		dst = append(dst, "")
	}
	for i, c := range src {
		if strings.TrimSpace(c) == "" {
			continue
		}
		if dst[i] != "" {
			dst[i] += " "
		}
		dst[i] += c
	}
	return dst
}

// repeatsHeader reports whether a line is the table's header printed again:
// at least two cells, and at least half of the filled ones, are a header cell
// or the start of one (the header cell may have its wrapped line joined to it).
// The page's carried header words and the first record are both tried.
func repeatsHeader(cells, carry, head []string) bool {
	match, n := 0, 0
	for i, c := range cells {
		c = strings.ToLower(strings.TrimSpace(c))
		if c == "" {
			continue
		}
		n++
		for _, h := range [][]string{carry, head} {
			if i < len(h) {
				hc := strings.ToLower(strings.TrimSpace(h[i]))
				if hc != "" && (c == hc || strings.HasPrefix(hc, c)) {
					match++
					break
				}
			}
		}
	}
	return match >= 2 && 2*match >= n
}
