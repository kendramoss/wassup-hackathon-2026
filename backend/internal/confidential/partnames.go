package confidential

import (
	"strings"
	"unicode"
)

// The recognizer reads many component names ("Brake Disc", "Wheel Hub") as
// people or organizations because they are two capitalised words. A
// recogniser hit is reclassified as a product term here, and only here, when it
// is structurally a product noun phrase. Every NER hit passes through
// productPhrases (called once from Detector.detect); nothing else reads these
// lists.
//
// A hit is kept as a product term only if ALL hold:
//
//	(a) its last word is a generic engineering-component noun (componentNouns);
//	(b) every other word is also a component noun, a trade word or a generic
//	    positional or functional modifier (partModifiers). A first name, a
//	    surname or any other open-class word fails here, so "Tarquin Spring"
//	    or "Jordan Hub" is never reclassified;
//	(c) it has two to four words, all letters;
//	(d) no word is a legal suffix, an honorific or title, or contains a party
//	    stem ("supplier", "customer", "contact", ...);
//	(e) no word is a word of any private entity in the case's inventory;
//	(f) it does not overlap a declared (strong) span, and is not preceded by a
//	    person or party cue ("Contact:", "Supplier:", "signed by").
//
// Anything else keeps the recognizer's reading unchanged. The lists are closed,
// general vocabulary: no brand, surname or part-number word is listed.

// componentNouns are generic engineering-component heads: fasteners, rotating
// and structural parts, seals and fluid-handling parts, enclosures and
// electrical hardware. They name what a thing is, not who made it.
var componentNouns = descriptorWords(`
 disc disk rotor drum hub member ring pin rail plate arm cap hook bracket bolt nut screw washer gear shaft spring valve
 housing cover frame seal bearing sleeve panel flange gasket bushing bush clamp clip hose pipe tube rod beam lever
 pulley sprocket chain belt blade fin vane lid mount mounting stud rivet insert adapter coupling fitting nozzle manifold
 gauge knob handle latch hinge cam piston cylinder stator coil terminal connector brace strut support spacer shim collar
 socket plug cage guard shield liner tray rack base block wheel tire tyre rim axle crossmember bumper fender muffler
 radiator pad lug key retainer grommet diaphragm impeller pinion yoke knuckle spindle swivel hanger anchor
`)

// partModifiers are the generic position, function and form words that stand
// before a component noun ("front", "rear", "cross", "designer", "hex").
// Component nouns, trade words and the existing technical modifier and head
// words are accepted as modifiers too; see isPartModifier.
var partModifiers = descriptorWords(`
 front rear left right upper lower inner outer top bottom side end center centre main flat round hex threaded drive
 brake steering engine suspension cross designer standard
`)

func isPartModifier(w string) bool {
	return componentNouns[w] || partModifiers[w] || tradeWords[w] || technicalHeads[w] || technicalModifiers[w]
}

// honorificsAndTitles and legalSuffixWords end or open a person or company
// name. They are checked defensively; the closed lexicon already excludes them.
var honorificsAndTitles = descriptorWords(`
 mr mrs ms miss mx dr prof professor sir madam hon rev director manager engineer officer president chairman ceo cfo cto
`)

var legalSuffixWords = descriptorWords(`
 ltd inc co corp llc llp plc gmbh ag sa srl bv nv oy ab as kg kk pte pvt bhd sdn limited incorporated corporation company
 holdings holding group sons bros partners
`)

// processHeads are process and operation words the detector already knows
// (tradeWords, technicalHeads). A registered functional id (the case's process
// vocabulary) also counts. Only a word that is already in those existing sets
// is accepted, so this adds no vocabulary.
var processHeads = map[string]bool{}

func init() {
	m := processHeads
	for _, w := range strings.Fields(`assembly cutting sewing weaving spinning moulding molding casting machining welding
		coating plating curing sintering extrusion injection lamination annealing tempering polishing grinding etching
		anodizing stamping forging`) {
		if tradeWords[w] || technicalHeads[w] {
			m[w] = true
		}
	}
}

const maxProductWords = 4

// partWords returns the lower-case words of s when every word is made only of
// letters; otherwise ok is false.
func partWords(s string) (words []string, ok bool) {
	for _, w := range strings.Fields(s) {
		for _, r := range w {
			if !unicode.IsLetter(r) {
				return nil, false
			}
		}
		words = append(words, strings.ToLower(w))
	}
	return words, len(words) > 0
}

// productNounPhrase reports whether words satisfy rules (a) to (d) and (e)
// against the inventory.
func productNounPhrase(words []string, inv *Inventory) bool {
	if len(words) < 2 || len(words) > maxProductWords || !componentNouns[words[len(words)-1]] {
		return false
	}
	for _, w := range words {
		if !isPartModifier(w) || honorificsAndTitles[w] || legalSuffixWords[w] || strictStem(w) {
			return false
		}
		if inv.hasWord(w) {
			return false
		}
	}
	return true
}

// hasWord reports whether any private entity of the case has w as a word.
func (inv *Inventory) hasWord(w string) bool {
	if inv == nil {
		return false
	}
	for i := range inv.items {
		for _, x := range inv.items[i].words {
			if x == w {
				return true
			}
		}
	}
	return false
}

func entityWords(value string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		out = append(out, w)
	}
	return out
}

// productPhrases applies the product noun phrase rule to the recognizer hits
// of found and returns the spans that remain: a product phrase is dropped, a
// leading process word is split off a person-like remainder, every other span
// is returned unchanged. stats counts a dropped phrase as a suppression.
func productPhrases(t string, found []nspan, inv *Inventory, groups map[string]bool, strong []atomSpan, stats *Stats) []nspan {
	out := found[:0:0]
	for _, f := range found {
		if !f.ner || f.s < 0 || f.e > len(t) || f.s >= f.e || overlapsAny(f, strong) {
			out = append(out, f)
			continue
		}
		if _, party := partyRoleBefore(t, f.s); party || reCueTail.MatchString(strings.TrimRight(t[:f.s], " ")) {
			out = append(out, f)
			continue
		}
		words, ok := partWords(t[f.s:f.e])
		if !ok {
			out = append(out, f)
			continue
		}
		if productNounPhrase(words, inv) {
			stats.NERSuppressed++
			continue
		}
		if len(words) >= 3 && (processHeads[words[0]] || groups[words[0]]) {
			rest := words[1:]
			// the remainder must still read as a name: it stays a span
			if !productNounPhrase(rest, inv) && !honorificsAndTitles[words[0]] && !strictStem(words[0]) && !inv.hasWord(words[0]) {
				i := f.s
				for i < f.e && !unicode.IsSpace(rune(t[i])) {
					i++
				}
				for i < f.e && unicode.IsSpace(rune(t[i])) {
					i++
				}
				if i < f.e {
					g := f
					g.s = i
					out = append(out, g)
					continue
				}
			}
		}
		out = append(out, f)
	}
	return out
}
