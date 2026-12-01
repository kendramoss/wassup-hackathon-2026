package confidential

import (
	"strings"
	"testing"
)

func TestSemanticQueryRetainsNonTokenTextAndSeparatesNeighbours(t *testing.T) {
	vocab := NewVocab()
	token, err := vocab.Token(ClassCompany, "Private Example Ltd")
	if err != nil {
		t.Fatal(err)
	}
	view := vocab.Freeze()
	for _, tc := range []struct{ input, want string }{
		{"steel" + token + "fabric", "steel fabric"},
		{"company person phone Germany HTS 8501.10 steel", "company person phone Germany HTS 8501.10 steel"},
		{"steel" + token + token + "fabric", "steel  fabric"},
		{"steel " + strings.ReplaceAll(strings.ReplaceAll(token, "[", string(rune(92))+"u005b"), "]", string(rune(92))+"u005d") + " fabric", "steel   fabric"},
		{"[COMPANY_bad] steel", "[COMPANY_bad] steel"},
	} {
		got, err := SemanticQuery(view, tc.input)
		if err != nil || got != tc.want {
			t.Fatalf("projection %q: got %q/%v want %q", tc.input, got, err, tc.want)
		}
	}
	foreign := NewVocab()
	other, _ := foreign.Token(ClassCompany, "Private Example Ltd")
	for _, input := range []string{other, strings.ReplaceAll(strings.ReplaceAll(other, "[", string(rune(92))+"u005b"), "]", string(rune(92))+"u005d")} {
		if _, err := SemanticQuery(view, input); err != ErrUnknownToken {
			t.Fatalf("foreign token accepted: %v", err)
		}
	}
}
