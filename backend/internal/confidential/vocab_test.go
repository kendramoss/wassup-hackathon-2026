package confidential

import (
	"regexp"
	"strings"
	"sync"
	"testing"
)

func TestVocabTokensAreOpaqueRandomAndStable(t *testing.T) {
	v := NewVocab()
	a, err := v.Token(ClassPerson, "Zanthe Quillfeather")
	if err != nil {
		t.Fatal(err)
	}
	if !TokenPattern.MatchString(a) {
		t.Fatalf("token %q does not match the public token grammar", a)
	}
	again, _ := v.Token(ClassPerson, "  zanthe   QUILLFEATHER ")
	if again != a {
		t.Fatalf("same entity, different spelling must share a token: %q vs %q", a, again)
	}
	other, _ := v.Token(ClassCompany, "Zanthe Quillfeather")
	if other == a {
		t.Fatal("tokens must not be shared across classes")
	}
	if strings.Contains(strings.ToLower(a), "zanthe") || strings.Contains(strings.ToLower(a), "quill") {
		t.Fatal("token leaks its value")
	}
	// A second vocabulary mints a different token for the same value: tokens are
	// random, not a function of the value.
	w := NewVocab()
	b, _ := w.Token(ClassPerson, "Zanthe Quillfeather")
	if a == b {
		t.Fatal("tokens must be random, not derived from the value")
	}
}

func TestVocabEntropy(t *testing.T) {
	v := NewVocab()
	seen := map[string]bool{}
	for i := 0; i < 5000; i++ {
		tok, err := v.Token(ClassPerson, "Person "+string(rune('a'+i%26))+strings.Repeat("x", i/26))
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(`_([a-z2-7]+)\]$`).FindStringSubmatch(tok)
		if len(m[1]) < 26 {
			t.Fatalf("token body %q carries fewer than 128 bits", m[1])
		}
		if seen[tok] {
			t.Fatal("token collision")
		}
		seen[tok] = true
	}
}

func TestVocabFreezeIsStableAgainstLaterDiscovery(t *testing.T) {
	v := NewVocab()
	first, _ := v.Token(ClassEmail, "a.person@mail.example.com")
	view := v.Freeze()
	second, _ := v.Token(ClassEmail, "other.person@mail.example.com")
	if _, ok := view.Value(second); ok {
		t.Fatal("a frozen view must not see later discoveries")
	}
	if got, ok := view.Value(first); !ok || got.Value != "a.person@mail.example.com" {
		t.Fatalf("frozen view lost an existing token: %+v %v", got, ok)
	}
	if tok, ok := view.Lookup(ClassEmail, "OTHER.person@mail.example.com"); ok || tok != "" {
		t.Fatal("frozen view must not mint")
	}
	again, _ := v.Token(ClassEmail, "a.person@mail.example.com")
	if again != first {
		t.Fatal("append-only discovery changed an existing token's meaning")
	}
}

func TestVocabConcurrentSameValueSameToken(t *testing.T) {
	v := NewVocab()
	var wg sync.WaitGroup
	toks := make([]string, 64)
	for i := range toks {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			toks[i], _ = v.Token(ClassCompany, "Brontule Sample S.A.")
		}(i)
	}
	wg.Wait()
	for _, x := range toks {
		if x != toks[0] {
			t.Fatal("concurrent minting produced two tokens for one value")
		}
	}
}

func TestVocabNormalisationPerClass(t *testing.T) {
	v := NewVocab()
	p1, _ := v.Token(ClassPhone, "+1 (202) 555-0116")
	p2, _ := v.Token(ClassPhone, "+12025550116")
	if p1 != p2 {
		t.Fatal("phone spellings of one number must share a token")
	}
	e1, _ := v.Token(ClassEmail, "Mixed.Case@Mail.Example.com")
	e2, _ := v.Token(ClassEmail, "mixed.case@mail.example.com")
	if e1 != e2 {
		t.Fatal("email case must not split a token")
	}
	if _, err := v.Token(ClassPerson, "   "); err == nil {
		t.Fatal("an empty value must be rejected")
	}
}
