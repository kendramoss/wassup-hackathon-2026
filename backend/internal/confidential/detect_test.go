package confidential

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func detect(t *testing.T, text string) []Span {
	t.Helper()
	d := NewDetector(nil)
	res, err := d.Detect(context.Background(), text, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res.Spans
}

func values(text string, spans []Span, c Class) []string {
	var out []string
	for _, s := range spans {
		if s.Class == c {
			out = append(out, text[s.Start:s.End])
		}
	}
	return out
}

func TestDetectPatternClasses(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		class Class
		want  string
	}{
		{"email", "write to ines.korvath@relay.example.org today", ClassEmail, "ines.korvath@relay.example.org"},
		{"email plus tag", "ines+orders@relay.example.org", ClassEmail, "ines+orders@relay.example.org"},
		{"email json escaped", `{"to":"ines.korvath@relay.example.org"}`, ClassEmail, `ines.korvath@relay.example.org`},
		{"email obfuscated", "ines.korvath [at] relay [dot] example.org", ClassEmail, "ines.korvath [at] relay [dot] example.org"},
		{"phone plus spaced", "call +44 7700 900 123 after", ClassPhone, "+44 7700 900 123"},
		{"phone us parens", "call (202) 555-0147 after", ClassPhone, "(202) 555-0147"},
		{"phone double zero", "tel 0044 7700 900123", ClassPhone, "0044 7700 900123"},
		{"url", "see https://portal.example.net/cases/55?x=1 now", ClassURL, "https://portal.example.net/cases/55?x=1"},
		{"url www", "see www.example.net/path now", ClassURL, "www.example.net/path"},
		{"ipv4", "from 198.51.100.77 at noon", ClassIP, "198.51.100.77"},
		{"ipv6", "from 2001:db8::8a2e:370:7334 at noon", ClassIP, "2001:db8::8a2e:370:7334"},
		{"tax id with label", "VAT no: XY 123456789 on file", ClassTaxID, "XY 123456789"},
		{"tax id tin", "TIN 98-7654321.", ClassTaxID, "98-7654321"},
		{"iban checksum", "pay GB82 WEST 1234 5698 7654 32 please", ClassBank, "GB82 WEST 1234 5698 7654 32"},
		{"account label", "Account number: 00123456789012", ClassBank, "00123456789012"},
		{"address", "ship to 41 Marrow Lane, Hollinford, ZZ 00417 soon", ClassAddress, "41 Marrow Lane, Hollinford, ZZ 00417"},
		{"address wrapped", "ship to 41 Marrow Lane,\nHollinford, ZZ 00417 soon", ClassAddress, "41 Marrow Lane,\nHollinford, ZZ 00417"},
		{"order reference", "re: PO-884213 delivery", ClassOrderRef, "PO-884213"},
		{"order keyword", "Order number: 7731-AX-02 delivered", ClassOrderRef, "7731-AX-02"},
		{"metadata author", "Author: Pellan Orwick\nTitle: Spec", ClassMetadata, "Pellan Orwick"},
		{"company suffix", "supplier Harrowgate Fasteners Ltd. confirmed", ClassCompany, "Harrowgate Fasteners Ltd."},
		{"company plus encoded", "Zorblat+Co.,+Ltd. confirmed", ClassCompany, "Zorblat+Co.,+Ltd."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := values(c.text, detect(t, c.text), c.class)
			for _, g := range got {
				if g == c.want {
					return
				}
			}
			t.Fatalf("class %s: want span %q, got %q", c.class, c.want, got)
		})
	}
}

func TestDetectDoesNotFlagNumbersThatLookLikeIdentifiers(t *testing.T) {
	for _, text := range []string{
		"Lot 202611290418 shipped",
		"batch 00-1461610 passed",
		"CAS No. 58264-98-6",
		"declared USD 71,642 per 500 units",
		"classified under 8481.80.9050 (HTSUS 2026 Revision 23)",
		"on 2026-11-29 the yield was 66.5%",
		"1234567890123 pieces",
		"see 19 C.F.R. 102.21 and HQ H301234",
		"version 2.4.1 of the schedule",
		"host 999.12.1.4 is not an address",
	} {
		if sp := detect(t, text); len(sp) != 0 {
			t.Errorf("%q: unexpected spans %+v", text, sp)
		}
	}
}

func TestLegalAtomsSurviveButAdjacentPIIDoesNot(t *testing.T) {
	text := "Country of origin: Vietnam (contact Zelda Marquis on +44 7700 900123), HTS 8481.80.9050, 19 C.F.R. 102.21."
	sp := detect(t, text)
	if got := values(text, sp, ClassPhone); len(got) != 1 || got[0] != "+44 7700 900123" {
		t.Fatalf("PII inside a nominal legal-description must still be found, got %v", got)
	}
	for _, s := range sp {
		v := text[s.Start:s.End]
		if strings.Contains(v, "Vietnam") || strings.Contains(v, "8481") || strings.Contains(v, "102.21") {
			t.Fatalf("legal atom %q was redacted", v)
		}
	}
}

func TestInventoryFindsKnownEntitiesAnywhereAtWordBoundaries(t *testing.T) {
	inv := NewInventory()
	inv.Add(ClassCompany, "Quillmoor")
	inv.Add(ClassPerson, "Tamsin Oorvell")
	d := NewDetector(nil)
	text := "QUILLMOOR agreed; Quillmoorish is not it; ask tamsin  OORVELL."
	res, err := d.Detect(context.Background(), text, inv)
	if err != nil {
		t.Fatal(err)
	}
	if got := values(text, res.Spans, ClassCompany); len(got) != 1 || got[0] != "QUILLMOOR" {
		t.Fatalf("company: %v", got)
	}
	if got := values(text, res.Spans, ClassPerson); len(got) != 1 || got[0] != "tamsin  OORVELL" {
		t.Fatalf("person: %v", got)
	}
}

func TestInventoryEntityEqualToACountryIsAmbiguousInFreeText(t *testing.T) {
	inv := NewInventory()
	inv.Add(ClassPlantName, "Mexico")
	d := NewDetector(nil)
	if _, err := d.Detect(context.Background(), "parts made in Mexico", inv); !errors.Is(err, ErrAmbiguousEntity) {
		t.Fatalf("want ErrAmbiguousEntity, got %v", err)
	}
	if _, err := d.Detect(context.Background(), "parts made elsewhere", inv); err != nil {
		t.Fatal(err)
	}
}

func TestApplyRedactsSourceBytesIncludingEscapes(t *testing.T) {
	src := `{"note":"mail ines.korvath\u0040relay.example.org or \u002b44 7700 900123 now"}`
	d := NewDetector(nil)
	res, err := d.Detect(context.Background(), src, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Apply(src, res.Spans, func(c Class, raw string) (string, error) { return "<" + string(c) + ">", nil })
	if err != nil {
		t.Fatal(err)
	}
	want := `{"note":"mail <email> or <phone> now"}`
	if out != want {
		t.Fatalf("got %s", out)
	}
}

func TestSpansDoNotRedactExistingTokens(t *testing.T) {
	v := NewVocab()
	tok, _ := v.Token(ClassCompany, "Harrowgate Fasteners Ltd.")
	text := "supplier " + tok + " confirmed"
	if sp := detect(t, text); len(sp) != 0 {
		t.Fatalf("an already-compiled token must not be re-detected: %+v", sp)
	}
}

func TestDetectBoundsInput(t *testing.T) {
	d := NewDetector(nil)
	d.MaxBytes = 100
	if _, err := d.Detect(context.Background(), strings.Repeat("a ", 100), nil); !errors.Is(err, ErrInputTooLarge) {
		t.Fatalf("want ErrInputTooLarge, got %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewDetector(nil).Detect(ctx, "x", nil); err == nil {
		t.Fatal("a cancelled context must stop detection")
	}
}
