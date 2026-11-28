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
var TokenPattern = regexp.MustCompile(`\[(?:PERSON|COMPANY|EMAIL|PHONE|ADDRESS|TAXID|BANK|URL|IP|META|ORDER|PLANT|SITE)_[a-z2-7]{26}\]`)

var tokenEnc = base32.StdEncoding.WithPadding(base32.NoPadding)

// Entry is one vocabulary item: a token and the confidential value it stands
// for. The value is the first spelling seen.
type Entry struct {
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
	entries []Entry
}

// NewVocab returns an empty vocabulary.
func NewVocab() *Vocab {
	return &Vocab{byKey: map[string]string{}, byToken: map[string]int{}}
}

func newVocabFrom(entries []Entry) *Vocab {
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
		v.entries = append(v.entries, Entry{Token: t, Class: class, Value: strings.TrimSpace(value)})
		return t, nil
	}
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

func (v *Vocab) snapshotEntries() []Entry {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]Entry(nil), v.entries...)
}

// View is an immutable snapshot of a vocabulary. Concurrent votes, plan
// variants and tool turns that share one View see one meaning per token.
// View has no marshalling methods and no way to list its values.
type View struct {
	byKey   map[string]string
	byToken map[string]Entry
}

func newView(entries []Entry) View {
	w := View{byKey: make(map[string]string, len(entries)), byToken: make(map[string]Entry, len(entries))}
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

// Value returns the entry a token stands for. Unknown tokens (forged, from
// another context, or minted after the view was frozen) are not found.
func (w View) Value(token string) (Entry, bool) {
	e, ok := w.byToken[token]
	return e, ok
}

// Has reports whether token belongs to this view.
func (w View) Has(token string) bool { _, ok := w.byToken[token]; return ok }

func vocabKey(class Class, value string) string {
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
