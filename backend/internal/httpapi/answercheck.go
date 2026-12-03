package httpapi

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// ReviewConfidenceCap is the confidence an answer is capped to when a
// post-check finds it is not grounded in the input or contradicts the
// ruling it cites. It is below every auto-accept bar.
const ReviewConfidenceCap = 0.6

// Reasons the post-checks give for sending an answer to review.
const (
	UngroundedReason   = "The answer names parts that are not in your list"
	MeaninglessReason  = "Most part names do not describe a part; add real names"
	PrecedentMixReason = "The cited ruling held a different origin; an expert should check"
	VagueReason        = "The parts are too vague to judge; a person should check"
)

// checkAnswer adjusts the engine's answer after it returns (#1247, #1254):
// key factors naming no input part are dropped, and an answer that names
// parts not in the input, rests on meaningless part names, or cites only
// rulings holding another origin is capped below the auto-accept bar. It
// returns the reason for review, or "" when the answer stands.
func checkAnswer(c domain.Case, p *domain.Prediction, prec PrecedentStore, hidden bool) string {
	var reasons []string
	if meaninglessParts(c.Product) {
		reasons = append(reasons, MeaninglessReason)
	}
	if !hidden {
		vocab := inputVocabulary(c)
		kept := p.KeyFactors[:0:0]
		dropped := false
		for _, f := range p.KeyFactors {
			if groundedFactor(f, vocab) {
				kept = append(kept, f)
			} else {
				dropped = true
			}
		}
		if dropped {
			p.KeyFactors = append(kept, "a part not in your list")
			reasons = append(reasons, UngroundedReason)
		}
	}
	if inventsStory(c, *p) {
		p.DecisiveStep = VagueReason
		p.Reasoning = VagueReason
		p.KeyFactors = []string{VagueReason}
		reasons = append(reasons, VagueReason)
	}
	if contradictsCitations(*p, prec) {
		reasons = append(reasons, PrecedentMixReason)
	}
	if len(reasons) == 0 {
		return ""
	}
	capConfidence(p)
	return strings.Join(reasons, "; ")
}

// commonParts are part names an answer tends to invent when the given names
// say nothing (#1308).
var commonParts = map[string]bool{"motor": true, "board": true, "gearbox": true, "gear": true, "battery": true, "housing": true,
	"cable": true, "fan": true, "compressor": true, "heating": true, "pump": true, "sensor": true, "display": true, "chip": true,
	"impeller": true, "blade": true, "switch": true, "magnet": true, "coil": true, "lens": true}

var assemblyIn = regexp.MustCompile(`(?i)assembl\w*\s+(?:is\s+|was\s+)?(?:in|at)\s+(?:the\s+)?([A-Za-z][A-Za-z ]{1,40})`)

// inventsStory reports whether the answer's decisive step or key factors name
// a common part absent from the input, or put assembly in a country where no
// given plant is.
func inventsStory(c domain.Case, p domain.Prediction) bool {
	if c.Product == nil || len(c.Product.Components) == 0 {
		return false
	}
	vocab := inputVocabulary(c)
	text := strings.Join(append([]string{p.DecisiveStep}, p.KeyFactors...), ". ")
	for _, w := range contentWords(text) {
		if commonParts[w] && !vocab[w] {
			return true
		}
	}
	plants := map[string]bool{}
	for _, pl := range c.Product.Plants {
		for _, o := range domain.CountryParts(domain.NormalizeCountry(pl.Country)) {
			plants[o] = true
		}
	}
	if len(plants) == 0 {
		return false
	}
	for _, m := range assemblyIn.FindAllStringSubmatch(text, -1) {
		words := strings.Fields(m[1])
		for n := len(words); n > 0; n-- {
			if name, ok := domain.KnownCountry(strings.Join(words[:n], " ")); ok {
				if !plants[name] {
					return true
				}
				break
			}
		}
	}
	return false
}

func capConfidence(p *domain.Prediction) {
	if p.CalibratedConfidence != nil {
		if *p.CalibratedConfidence > ReviewConfidenceCap {
			v := ReviewConfidenceCap
			p.CalibratedConfidence = &v
		}
		return
	}
	if p.Confidence > ReviewConfidenceCap {
		p.Confidence = ReviewConfidenceCap
	}
}

// meaninglessParts reports whether most part names have fewer than two letters.
func meaninglessParts(pr *domain.Product) bool {
	if pr == nil || len(pr.Components) == 0 {
		return false
	}
	bad := 0
	for _, comp := range pr.Components {
		letters := 0
		for _, r := range comp.Name {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		if letters < 2 {
			bad++
		}
	}
	return bad*2 > len(pr.Components)
}

// contradictsCitations is true when the answer cites rulings with a recorded
// origin and none of them held the predicted origin.
func contradictsCitations(p domain.Prediction, prec PrecedentStore) bool {
	if prec == nil || p.Origin == "" {
		return false
	}
	want := map[string]bool{}
	for _, o := range domain.CountryParts(domain.NormalizeCountry(p.Origin)) {
		want[o] = true
	}
	known := 0
	for _, id := range p.CitedRulings {
		r, ok := prec.Get(id)
		if !ok || strings.TrimSpace(r.Origin) == "" {
			continue
		}
		known++
		for _, o := range domain.CountryParts(domain.NormalizeCountry(r.Origin)) {
			if want[o] {
				return false
			}
		}
	}
	return known > 0
}

func inputVocabulary(c domain.Case) map[string]bool {
	texts := []string{c.Facts}
	if pr := c.Product; pr != nil {
		texts = append(texts, pr.Name, pr.Description, pr.Family)
		for _, comp := range pr.Components {
			texts = append(texts, comp.Name, comp.Group)
		}
		for _, op := range pr.Operations {
			texts = append(texts, op.Name, op.Group)
		}
		for _, pl := range pr.Plants {
			texts = append(texts, pl.Name)
		}
	}
	v := map[string]bool{}
	for _, t := range texts {
		for _, w := range contentWords(t) {
			v[w] = true
		}
	}
	return v
}

// groundedFactor is false only when a factor names something (has content
// words) and none of them appears in the input.
func groundedFactor(f string, vocab map[string]bool) bool {
	words := contentWords(f)
	if len(words) == 0 {
		return true
	}
	for _, w := range words {
		if vocab[w] {
			return true
		}
	}
	return false
}

func contentWords(s string) []string {
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var out []string
	for _, w := range fields {
		if len([]rune(w)) < 3 || genericWords[w] {
			continue
		}
		w = singular(w)
		if s, ok := synonyms[w]; ok {
			w = s
		}
		if genericWords[w] {
			continue
		}
		out = append(out, w)
	}
	return out
}

func singular(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 4 && (strings.HasSuffix(w, "ches") || strings.HasSuffix(w, "shes") || strings.HasSuffix(w, "xes") || strings.HasSuffix(w, "sses")):
		return w[:len(w)-2]
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
		return w[:len(w)-1]
	}
	return w
}

var synonyms = map[string]string{
	"pcb": "board", "pcba": "board", "circuit": "board", "circuitry": "board", "electronic": "board", "electronics": "board",
	"casing": "housing", "enclosure": "housing", "shell": "housing", "case": "housing",
	"cord": "cable", "wire": "cable", "wiring": "cable", "harness": "cable",
	"cell": "battery", "pack": "battery",
	"engine": "motor", "rotor": "motor", "stator": "motor",
	"heater": "heating", "heat": "heating",
}

func init() {
	for _, w := range strings.Fields(`the and with from for which that this are was were its into where key main majority most all other
		assembly assembled assemble assembling final finished performed perform performs substantial transformation transformed transform
		origin country made manufacture manufactured manufacturing produced produce production process processing processed
		component part product goods article essential character name use value cost labor labour sourced source imported import
		export exported operation step complex simple minor significant design designed engineering testing tested test packaging packed
		worker plant factory facility site ruling cbp precedent decisive critical primary core functional function provides provide imparts
		impart done carried out occurs occur takes take place material raw subassembly unit item together combined integration integrated
		completed complete not only while both each has have had being been their there than more less input various several multiple
		new different same single entire whole level high low significant major minor based due because also however thus therefore
		china chinese thailand thai vietnam vietnamese mexico mexican taiwan taiwanese japan japanese korea korean malaysia malaysian
		india indian indonesia indonesian germany german united states america american usa canada canadian philippines cambodia
		bangladesh turkey italy italian france french singapore hong kong europe european asia asian domestic foreign overseas local
		occurred performed manufacturer supplier suppliers within under over after before during between such these those`) {
		genericWords[w] = true
	}
}

var genericWords = map[string]bool{}
