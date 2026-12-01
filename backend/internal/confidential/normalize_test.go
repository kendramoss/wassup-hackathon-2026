package confidential

import "testing"

func TestNormalizeDecodesEscapesAndMapsBackToSource(t *testing.T) {
	cases := []struct{ name, src, wantNorm string }{
		{"json unicode escape", `to A\u00e9 now`, "to A\u00e9 now"},
		{"surrogate pair", `x \ud83d\ude00 y`, "x \U0001F600 y"},
		{"json newline", `a\nb`, "a\nb"},
		{"fullwidth at", "bob\uff20mail.example.com", "bob@mail.example.com"},
		{"zero width removed", "bo\u200bb@mail.example.com", "bob@mail.example.com"},
		{"percent at", "bob%40mail.example.com", "bob@mail.example.com"},
		{"bracket at", "bob [at] mail [dot] example.com", "bob@mail.example.com"},
		{"paren at", "bob(at)mail.example.com", "bob@mail.example.com"},
		{"percent sign alone kept", "66.5% and 100%", "66.5% and 100%"},
		{"bad escape kept", `a\u00zz b`, `a\u00zz b`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := normalize(c.src)
			if n.text != c.wantNorm {
				t.Fatalf("normalize(%q) = %q, want %q", c.src, n.text, c.wantNorm)
			}
			if len(n.start) != len(n.text) || len(n.end) != len(n.text) {
				t.Fatal("offset map must cover every normalized byte")
			}
		})
	}
}

func TestNormalizeSpanMapsToWholeEscapeSequences(t *testing.T) {
	src := `mail b\u006fb@x.example.com now`
	n := normalize(src)
	i := indexOf(n.text, "bob@x.example.com")
	s, e := n.source(i, i+len("bob@x.example.com"))
	if got := src[s:e]; got != `b\u006fb@x.example.com` {
		t.Fatalf("source range = %q", got)
	}
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
