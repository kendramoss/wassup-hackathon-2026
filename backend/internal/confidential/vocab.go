package confidential

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// TokenPattern is the public grammar of a token: "[" CODE "_" 26 base32
// characters "]". Twenty-six base32 characters carry 130 random bits. The
// grammar is public; a string that matches it is NOT thereby valid, only the
// vocabulary of the authorised context says which tokens exist.
var TokenPattern = regexp.MustCompile(`\[(?:PERSON|COMPANY|EMAIL|PHONE|ADDRESS|TAXID|BANK|URL|IP|META|ORDER|PLANT|SITE|GROUP)_[a-z2-7]{26}\]`)

var tokenEnc = base32.StdEncoding.WithPadding(base32.NoPadding)

// entry is one vocabulary item: a token and the confidential value it stands
// for (the first spelling seen). It is unexported on purpose: only this
// package, and only the human restoration path, may read values back.
type entry struct {
	Token string `json:"t"`
	Class Class  `json:"c"`
	Value string `json:"v"`
}

// Vocab is the append-only token map of one case-version context. Tokens are
// cryptographically random and never derived from the value; a name's token in
// one context says nothing about its token in another. Safe for concurrent use.
//
// Vocab holds raw values: it must never be marshalled, logged or returned
// across a trust boundary. It has no exported fields or marshalling methods.
type Vocab struct {
	mu      sync.Mutex
	byKey   map[string]string
	byToken map[string]int
	entries []entry
}

// NewVocab returns an empty vocabulary.
func NewVocab() *Vocab {
	return &Vocab{byKey: map[string]string{}, byToken: map[string]int{}}
}

func newVocabFrom(entries []entry) *Vocab {
	v := NewVocab()
	for _, e := range entries {
		v.byKey[vocabKey(e.Class, e.Value)] = e.Token
		v.byToken[e.Token] = len(v.entries)
		v.entries = append(v.entries, e)
	}
	return v
}

// ErrEmptyValue is returned when asked to tokenize a value that is blank.
var ErrEmptyValue = errors.New("confidential: empty value")

// Token returns the token for (class, value), minting one if the value is new.
// An existing token's meaning never changes.
func (v *Vocab) Token(class Class, value string) (string, error) {
	code, ok := tokenCode[class]
	k := vocabKey(class, value)
	if !ok || k == "" {
		return "", ErrEmptyValue
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if t, ok := v.byKey[k]; ok {
		return t, nil
	}
	for {
		var b [17]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		t := "[" + code + "_" + strings.ToLower(tokenEnc.EncodeToString(b[:])[:26]) + "]"
		if _, dup := v.byToken[t]; dup {
			continue
		}
		v.byKey[k] = t
		v.byToken[t] = len(v.entries)
		v.entries = append(v.entries, entry{Token: t, Class: class, Value: exactOrTrimmed(class, value)})
		return t, nil
	}
}

func (v *Vocab) byTokenLookup(tok string) (entry, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	i, ok := v.byToken[tok]
	if !ok {
		return entry{}, false
	}
	return v.entries[i], true
}

// Len is the number of entries.
func (v *Vocab) Len() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.entries)
}

// Freeze returns an immutable view of the current entries.
func (v *Vocab) Freeze() View {
	v.mu.Lock()
	defer v.mu.Unlock()
	return newView(v.entries)
}

func (v *Vocab) snapshotEntries() []entry {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]entry(nil), v.entries...)
}

// View is the model-facing, immutable snapshot of one context's vocabulary.
// Concurrent votes, plan variants and tool turns that share one View see one
// meaning per token. It can check tokens and find known raw values in text
// (offsets only), but it can NOT return an original: restoration is a
// separate, human-only Service call. It has no marshalling support and no
// way to list its values.
type View struct {
	byKey   map[string]string
	byToken map[string]entry
	idx     *knownIndex
}

type knownIndex struct {
	once sync.Once
	res  []knownItem
	ents []entry
}

type knownItem struct {
	class Class
	re    *regexp.Regexp
}

func newView(entries []entry) View {
	w := View{byKey: make(map[string]string, len(entries)), byToken: make(map[string]entry, len(entries)), idx: &knownIndex{ents: append([]entry(nil), entries...)}}
	for _, e := range entries {
		w.byKey[vocabKey(e.Class, e.Value)] = e.Token
		w.byToken[e.Token] = e
	}
	return w
}

// Len is the number of entries in the view.
func (w View) Len() int { return len(w.byToken) }

// Lookup returns the existing token for (class, value) without minting.
func (w View) Lookup(class Class, value string) (string, bool) {
	t, ok := w.byKey[vocabKey(class, value)]
	return t, ok
}

// Has reports whether token belongs to this view.
func (w View) Has(token string) bool { _, ok := w.byToken[token]; return ok }

// value is the restoration read. Unexported: only the human restore path in
// this package uses it.
func (w View) value(token string) (entry, bool) {
	e, ok := w.byToken[token]
	return e, ok
}

// CheckTokens verifies that every token-shaped string in text belongs to this
// view. Guards use it on model output and tool arguments: a token the view
// does not know (forged, from another case version or tenant) fails with
// ErrUnknownToken instead of being looked up anywhere else. The same bounded
// normalization as FindKnown prevents an escaped spelling hiding ownership.
func (w View) CheckTokens(text string) error {
	for _, tok := range TokenPattern.FindAllString(normalize(text).text, -1) {
		if !w.Has(tok) {
			return ErrUnknownToken
		}
	}
	return nil
}

// SemanticQuery removes only this view's opaque identities from retrieval text.
// It never restores originals or changes the model-facing representation.
func SemanticQuery(w View, text string) (string, error) {
	n := normalize(text)
	var spans []Span
	for _, token := range TokenPattern.FindAllStringIndex(n.text, -1) {
		if !w.Has(n.text[token[0]:token[1]]) {
			return "", ErrUnknownToken
		}
		start, end := n.source(token[0], token[1])
		spans = append(spans, Span{Start: start, End: end})
	}
	var out strings.Builder
	last := 0
	for _, span := range Merge(spans) {
		out.WriteString(text[last:span.Start])
		out.WriteByte(' ')
		last = span.End
	}
	out.WriteString(text[last:])
	return out.String(), nil
}

// FindKnown returns the spans of text (offsets into text, no values) that
// spell a raw value this context tokenized, case-insensitively and across
// escapes. A guard uses it to detect a raw original in model output or a tool
// call without being able to read any original. Matches wholly inside an exact
// context-owned token are protocol text, not raw originals; overlapping matches
// and matches inside unknown or foreign tokens are never excluded.
func (w View) FindKnown(text string) []Span {
	if w.idx == nil {
		return nil
	}
	w.idx.once.Do(func() {
		for _, e := range w.idx.ents {
			if re := inventoryRegexp(e.Value); re != nil {
				w.idx.res = append(w.idx.res, knownItem{class: e.Class, re: re})
			}
		}
	})
	n := normalize(text)
	var owned []atomSpan
	for _, token := range TokenPattern.FindAllStringIndex(n.text, -1) {
		if w.Has(n.text[token[0]:token[1]]) {
			owned = append(owned, atomSpan{token[0], token[1]})
		}
	}
	var spans []Span
	for _, it := range w.idx.res {
		for pos := 0; pos <= len(n.text); {
			m := it.re.FindStringSubmatchIndex(n.text[pos:])
			if m == nil {
				break
			}
			start, end := pos+m[2], pos+m[3]
			if !fullyInside(nspan{s: start, e: end}, owned) {
				if a, b := n.source(start, end); a < b {
					spans = append(spans, Span{Start: a, End: b, Class: it.class})
				}
			}
			pos += m[3]
		}
	}
	return Merge(spans)
}

func vocabKey(class Class, value string) string {
	// Domain graph ids and plant labels are exact references: two valid ids
	// that differ only by case or spacing are two plants, never one token.
	if class == ClassPlantID || class == ClassPlantName || class == ClassGroup {
		if strings.TrimSpace(value) == "" {
			return ""
		}
		return string(class) + "\x00" + value
	}
	s := norm.NFKC.String(strings.TrimSpace(value))
	switch class {
	case ClassPhone:
		var b strings.Builder
		for i, r := range s {
			if r == '+' && i == 0 || unicode.IsDigit(r) {
				b.WriteRune(r)
			}
		}
		s = b.String()
		if len(strings.TrimPrefix(s, "+")) == 0 {
			return ""
		}
	default:
		s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	}
	if s == "" {
		return ""
	}
	return string(class) + "\x00" + s
}

func exactOrTrimmed(class Class, value string) string {
	if class == ClassPlantID || class == ClassPlantName || class == ClassGroup {
		return value
	}
	return strings.TrimSpace(value)
}
