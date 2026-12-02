package confidential

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"

	"github.com/jdkato/prose/v3"
)

// NER is the local English named-entity recognizer: github.com/jdkato/prose/v3
// v3.3.2 (MIT), whose averaged-perceptron tagger and maximum-entropy chunker
// are embedded in the binary. It makes no network call and loads no file.
//
// Only PERSON and ORGANIZATION entities are used. Places (GPE) are never
// redacted: countries and manufacturing locations are decision-critical.
// The model is statistical, English only and unmeasured on real customer
// text; it supplements structured fields, patterns and inventories, it does
// not replace them. See DEPENDENCIES.md for measured limits.
type NER struct{}

// NewNER returns the embedded recognizer. Models are loaded lazily, once per
// process, and are safe for concurrent use.
func NewNER() *NER { return &NER{} }

// materialsAndAgencies are generic legal and material proper nouns that the
// model labels as people or organizations. They carry no personal or
// company-confidential meaning, and replacing them would change a decision.
// This list suppresses only whole-entity NER hits; it never exempts text from
// the pattern, field-role or inventory detectors.
var materialsAndAgencies = map[string]bool{}

func init() {
	for _, w := range []string{
		"kevlar", "teflon", "nomex", "mylar", "bakelite", "formica", "neoprene", "nylon", "lycra", "spandex",
		"gore-tex", "velcro", "plexiglas", "lucite", "portland cement", "kraft paper", "kraft",
		"customs", "u.s. customs", "customs and border protection", "u.s. customs and border protection",
		"cbp", "ustr", "wto", "usmca", "nafta", "itc", "usitc", "hmrc", "ccc", "fda", "epa", "usda",
		"harmonized tariff schedule", "general rules of interpretation", "federal register",
		"court of international trade", "ruling", "headquarters", "customs rulings online",
		"united nations", "european union", "world customs organization",
	} {
		materialsAndAgencies[w] = true
	}
}

func suppressedEntity(text string) bool {
	k := strings.ToLower(strings.Join(strings.Fields(strings.Trim(text, " .,;:")), " "))
	return materialsAndAgencies[k] || strings.HasPrefix(k, "u.s. customs") || strings.HasPrefix(k, "customs and border")
}

// maxEntityBytes bounds one entity; a longer hit is the model chaining a
// delimited row or sentence fragment together, not a name.
const maxEntityBytes = 64

// find returns PERSON and ORGANIZATION spans (byte offsets into text) and the
// number of hits suppressed as generic legal or material terms.
//
// It runs the model over two views. The whole text gives sentence context.
// Delimiter-separated cells (CSV, JSON, table cells) that are shaped like a
// two-to-four word name are shown to the model behind a neutral "Contact: "
// frame, diacritics folded, because a bare name has no sentence context and
// the model alone misses it. A cell hit must cover most of the cell.
func (n *NER) find(ctx context.Context, text string) (spans []Span, suppressed int, err error) {
	spans, suppressed, err = n.run(ctx, text, 0, false)
	if err != nil {
		return nil, 0, err
	}
	for _, seg := range cells(text) {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		view := foldMarks(seg.text)
		if isAllCaps(view) {
			view = titleCase(view)
		}
		const frame = "Contact: "
		got, _, err := n.run(ctx, frame+view+".", 0, true)
		if err != nil {
			return nil, 0, err
		}
		for _, g := range got {
			if g.Start >= len(frame) && (g.End-g.Start)*10 >= len(view)*7 {
				spans = append(spans, Span{Start: seg.start, End: seg.start + len(seg.text), Class: ClassPerson, mixed: mixedCountryTrade(seg.text)})
				break
			}
		}
	}
	return spans, suppressed, nil
}

func (n *NER) run(ctx context.Context, text string, base int, personOnly bool) ([]Span, int, error) {
	doc, err := prose.NewDocumentContext(ctx, text, prose.WithSegmentation(false))
	if err != nil {
		return nil, 0, err
	}
	var spans []Span
	suppressed := 0
	for _, e := range doc.Entities() {
		var c Class
		switch e.Label {
		case "PERSON":
			c = ClassPerson
		case "ORGANIZATION":
			c = ClassCompany
		default:
			continue
		}
		if personOnly && c != ClassPerson {
			continue
		}
		if len(e.Text) > maxEntityBytes || strings.ContainsAny(e.Text, ",;|\n\r\t@:0123456789") {
			continue
		}
		if suppressedEntity(e.Text) || (allTradeWords(e.Text) && !(c == ClassPerson && personCue(text, e.Start, e.End()))) {
			suppressed++
			continue
		}
		if c == ClassPerson && len(strings.Fields(e.Text)) < 2 {
			continue // a lone capitalised word is too often a sentence-initial noun
		}
		spans = append(spans, Span{Start: base + e.Start, End: base + e.End(), Class: c, mixed: mixedCountryTrade(e.Text)})
	}
	return spans, suppressed, nil
}

// tradeWords are ordinary product, material and document nouns. An entity-model
// hit containing one is a product or document phrase, not a person or company.
var tradeWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`cotton wool silk polyester nylon steel iron aluminum aluminium copper brass zinc rubber plastic
		fabric yarn fibre fiber textile leather wood paper glass ceramic battery batteries wheel wheels bracket assembly component
		components part parts motor engine pump valve cable wire harness packing list invoice commercial bill lading certificate
		origin declaration schedule tariff duty classification heading subheading chapter section note notes product products goods
		material materials finished raw knit woven dyed cutting sewing weaving spinning moulding molding casting machining welding
		lithium cell cells module modules panel panels frame frames housing cover lining sole upper insole shirt shirts trousers
		garment garments apparel footwear furniture machinery equipment tool tools fastener fasteners bolt bolts screw screws
		circuit circuits board boards printed pcb pcba pca smt led leds lamp lamps light lights lens lenses assemblies harnesses sealing seal seals variant
		integrated semiconductor semiconductors wafer wafers die dies chip chips silicon substrate substrates`) {
		tradeWords[w] = true
	}
}

// allTradeWords reports whether every word of s is an ordinary product,
// material or document noun ("Cotton Fabric"). A phrase with any other word
// ("Marlowe Wood") is not a product phrase and keeps its person reading.
func allTradeWords(s string) bool {
	product, origin, country, other := wordKinds(s)
	if other > 0 {
		return false
	}
	// A country word is part of a legal phrase here only as an origin marker
	// ("Vietnam-origin", "Thailand origin").
	if country > 0 {
		return origin > 0 && product == 0
	}
	return product+origin > 0
}

// mixedCountryTrade reports a country word beside product words and nothing
// else ("Vietnam Cotton Fabric", "Jordan Steel"). It reads equally as an origin
// and material descriptor or as a person, so Detect decides from context.
func mixedCountryTrade(s string) bool {
	product, _, country, other := wordKinds(s)
	return other == 0 && country > 0 && product > 0
}

func wordKinds(s string) (product, origin, country, other int) {
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch {
		case originWords[w]:
			origin++
		case tradeWords[w]:
			product++
		case isCountryWord(w):
			country++
		default:
			other++
		}
	}
	return
}

var originWords = map[string]bool{"origin": true, "origins": true, "produced": true, "made": true, "manufactured": true, "assembled": true}

// demonyms are origin adjectives ("Chinese-origin PCBA"); they mark origin
// like the word "origin" does.
func init() {
	for _, w := range strings.Fields(`chinese thai vietnamese korean japanese taiwanese malaysian indonesian indian mexican cambodian
		filipino singaporean turkish german italian french spanish polish czech hungarian brazilian canadian american`) {
		originWords[w] = true
	}
}

// isCountryWord reports whether w is one of the words of a country name.
func isCountryWord(w string) bool {
	for _, c := range domain.CountryTable() {
		for _, p := range strings.Fields(strings.ToLower(c)) {
			if p == w {
				return true
			}
		}
	}
	return false
}

// foldMarks removes combining marks after canonical decomposition.
func foldMarks(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type cell struct {
	text  string
	start int
}

// cells splits text on delimiters into trimmed cells of two to six words.
func cells(text string) []cell {
	var out []cell
	for _, value := range delimitedCells(text) {
		if nameShaped(value.text) {
			out = append(out, value)
		}
	}
	return out
}

func delimitedCells(text string) []cell {
	var out []cell
	start := 0
	flush := func(end int) {
		raw := text[start:end]
		t := strings.TrimSpace(raw)
		if t != "" {
			off := start + strings.Index(raw, t)
			out = append(out, cell{text: t, start: off})
		}
	}
	for i := 0; i < len(text); i++ {
		if cellBoundary(text, i) {
			flush(i)
			start = i + 1
		}
	}
	flush(len(text))
	return out
}

func isAllCaps(s string) bool {
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			if !unicode.IsUpper(r) {
				return false
			}
			letters++
		}
	}
	return letters >= 4
}

// titleCase lowercases all but each word's first letter.
func titleCase(s string) string {
	var b strings.Builder
	wordStart := true
	for _, r := range s {
		switch {
		case unicode.IsLetter(r):
			if !wordStart {
				r = unicode.ToLower(r)
			}
			wordStart = false
		case r != '\'':
			wordStart = true
		}
		b.WriteRune(r)
	}
	return b.String()
}

// nameShaped reports whether a cell is two to four capitalised alphabetic
// words, none of them a trade word, and not a country.
func nameShaped(t string) bool {
	if len(t) > maxEntityBytes {
		return false
	}
	ws := strings.Fields(t)
	if len(ws) < 2 || len(ws) > 4 || allTradeWords(t) {
		return false
	}
	for _, w := range ws {
		r, _ := utf8.DecodeRuneInString(w)
		if !unicode.IsUpper(r) {
			return false
		}
		for _, x := range w {
			if !unicode.IsLetter(x) && x != '\'' && x != '-' && x != '.' {
				return false
			}
		}
	}
	_, country := domain.KnownCountry(t)
	return !country
}
