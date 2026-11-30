package confidential

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// normText is a source string rewritten into the form detectors read, with a
// map from every normalized byte back to the source bytes it came from, so a
// span found in the normalized text redacts the whole original, escape
// sequences included.
type normText struct {
	text       string
	start, end []int
	// fixed holds source ranges that are dialect structure (line prefixes,
	// separators, quote marks, line ends). A detected span never replaces them.
	fixed []atomSpan
	// sheet is the row structure of spreadsheet blocks, parsed from the
	// source before any normalisation; sheetArea is where those blocks sit in
	// text.
	sheet     []sheetLine
	sheetArea []atomSpan
}

var (
	obfAt  = regexp.MustCompile(`(?i)^\s*[\[\(\{]\s*at\s*[\]\)\}]\s*`)
	obfDot = regexp.MustCompile(`(?i)^\s*[\[\(\{]\s*dot\s*[\]\)\}]\s*`)
)

// normalize decodes JSON string escapes (\uXXXX with surrogate pairs, \n, \t,
// \r, \", \\, \/), a short list of percent escapes, folds compatibility forms
// (full-width characters) with per-rune NFKC, drops zero-width characters and
// reads "[at]" / "[dot]" style obfuscation. Combining sequences are not
// composed across runes.
func normalize(src string) normText {
	var b strings.Builder
	var st, en []int
	emit := func(s string, from, to int) {
		b.WriteString(s)
		for i := 0; i < len(s); i++ {
			st = append(st, from)
			en = append(en, to)
		}
	}
	prevOut := func() byte {
		if b.Len() == 0 {
			return 0
		}
		return b.String()[b.Len()-1]
	}
	for i := 0; i < len(src); {
		c := src[i]
		if c == '\\' && i+1 < len(src) {
			switch src[i+1] {
			case 'n':
				emit("\n", i, i+2)
				i += 2
				continue
			case 'r':
				emit("\r", i, i+2)
				i += 2
				continue
			case 't':
				emit("\t", i, i+2)
				i += 2
				continue
			case '"', '\\', '/':
				emit(string(src[i+1]), i, i+2)
				i += 2
				continue
			case 'u':
				if r, n := hexRune(src[i:]); n > 0 {
					emit(foldRune(r), i, i+n)
					i += n
					continue
				}
			}
		}
		if c == '%' && i+2 < len(src) {
			if v, err := strconv.ParseUint(src[i+1:i+3], 16, 8); err == nil {
				switch byte(v) {
				case '@', '.', ':', '/', '+', ' ', '-', '_', ',':
					emit(string(rune(v)), i, i+3)
					i += 3
					continue
				}
			}
		}
		if m := obfAt.FindString(src[i:]); m != "" && isMailChar(prevOut()) {
			emit("@", i, i+len(m))
			i += len(m)
			continue
		}
		if m := obfDot.FindString(src[i:]); m != "" && isMailChar(prevOut()) {
			emit(".", i, i+len(m))
			i += len(m)
			continue
		}
		r, size := utf8.DecodeRuneInString(src[i:])
		if r == utf8.RuneError && size == 1 {
			emit("\ufffd", i, i+1)
			i++
			continue
		}
		emit(foldRune(r), i, i+size)
		i += size
	}
	return normText{text: b.String(), start: st, end: en}
}

func isMailChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c >= 0x80
}

func foldRune(r rune) string {
	switch r {
	case '\u200b', '\u200c', '\u200d', '\u2060', '\ufeff', '\u00ad':
		return ""
	}
	return norm.NFKC.String(string(r))
}

func hexRune(s string) (rune, int) {
	if len(s) < 6 {
		return 0, 0
	}
	v, err := strconv.ParseUint(s[2:6], 16, 32)
	if err != nil {
		return 0, 0
	}
	r := rune(v)
	if r >= 0xD800 && r < 0xDC00 {
		if len(s) >= 12 && s[6] == '\\' && s[7] == 'u' {
			if lo, err := strconv.ParseUint(s[8:12], 16, 32); err == nil && lo >= 0xDC00 && lo < 0xE000 {
				return 0x10000 + (r-0xD800)<<10 + rune(lo) - 0xDC00, 12
			}
		}
		return 0, 0
	}
	if r >= 0xDC00 && r < 0xE000 {
		return 0, 0
	}
	return r, 6
}

// source maps a normalized byte range [a,b) to the source byte range it came
// from.
func (n normText) source(a, b int) (int, int) {
	if a >= b || a < 0 || b > len(n.text) {
		return 0, 0
	}
	return n.start[a], n.end[b-1]
}
