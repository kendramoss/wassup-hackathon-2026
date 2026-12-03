package confidential

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpcorpus"
)

// Field says what a string is, so legal and functional facts are validated as
// atomic typed values instead of being scanned (and mangled) as prose. A
// typed field is preserved only if its whole value passes the type's strict
// shape; a value that does not (a country field holding "Vietnam, contact ...")
// is treated as free text and detected. Typed preservation is never a bypass
// for arbitrary text in a field with a legal-sounding name.
type Field int

const (
	FieldFree               Field = iota // prose, names, descriptions: always detected
	FieldCountry                         // a country of the domain table, or "A/B" of two
	FieldHTS                             // an HTS heading to 10-digit code
	FieldEdition                         // "HTSUS 2026 Revision 23"
	FieldFunctionalID                    // a lower-case snake_case operation or capability group
	FieldMissingness                     // "not stated", "unknown", ...
	FieldValueUnit                       // "USD 62153 per 100 units", "66.5%"
	FieldCitation                        // "19 C.F.R. 102.21", "HQ H301234"
	FieldMarket                          // a jurisdiction market code: us, eu, uk, ca, jp, kr, au, mx, other
	FieldJurisdictionSource              // "chosen", "detected" or "default"
	FieldTradeAgreement                  // an exact server-owned Japan agreement code or accepted name
)

var (
	htsShape        = regexp.MustCompile(`^[0-9]{4}(?:[. ]?[0-9]{2}){0,3}$`)
	editionShape    = regexp.MustCompile(`^(?:HTSUS\s+)?\d{4}(?:\s+(?:Revision|Rev\.?)\s+\d{1,3})?$`)
	functionalShape = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)
	citationShape   = regexp.MustCompile(`^(?:\d{1,2}\s*C\.?F\.?R\.?\s*(?:\x{a7}\s*)?\d+(?:\.\d+)*|(?:HQ|NY|NYL)\s?[A-Z]?\d{5,7}|[HNW]\d{6})$`)
	valueShape      = regexp.MustCompile(`^(?:([A-Z]{3})\s?)?\d[\d,]*(?:\.\d+)?(?:(\s?%)|(?:\s+(?:per|/)\s*(?:\d[\d,]*\s*)?)?(?:\s?([A-Za-z0-9]{1,12}))?)$`)
	missingWords    = map[string]bool{"not stated": true, "unknown": true, "not provided": true, "missing": true, "n/a": true, "not available": true, "none": true, "not specified": true}
)

var (
	currencies = map[string]bool{"USD": true, "EUR": true, "GBP": true, "JPY": true, "CNY": true, "MXN": true, "CAD": true, "AUD": true, "KRW": true, "INR": true, "VND": true, "THB": true, "IDR": true, "MYR": true, "PHP": true, "TWD": true, "HKD": true, "CHF": true, "BRL": true, "TRY": true}
	units      = map[string]bool{}
	markets    = map[string]bool{"us": true, "eu": true, "uk": true, "ca": true, "jp": true, "kr": true, "au": true, "mx": true, "other": true}
)

func init() {
	for _, u := range strings.Fields(`unit units piece pieces pc pcs each pair pairs dozen set sets kg kgs g lb lbs oz t ton tons tonne tonnes
		m m2 m3 sqm cm mm ft yd yds l litre litres liter liters ml gal carton cartons box boxes roll rolls`) {
		units[u] = true
	}
}

func validTyped(f Field, s string) bool {
	t := strings.TrimSpace(s)
	switch f {
	case FieldTradeAgreement:
		for code, name := range jpcorpus.AgreementNames {
			if strings.EqualFold(t, code) || strings.EqualFold(t, name) {
				return true
			}
		}
		return false
	case FieldCountry:
		if t == "European Union" {
			return true
		}
		n := domain.NormalizeCountry(t)
		if n == "" {
			return false
		}
		if domain.ISOCountry(t) {
			return true
		}
		for _, part := range domain.CountryParts(n) {
			if _, ok := domain.KnownCountry(part); !ok {
				return false
			}
		}
		return true
	case FieldHTS:
		return htsShape.MatchString(t)
	case FieldEdition:
		return editionShape.MatchString(t)
	case FieldFunctionalID:
		return functionalShape.MatchString(t) && !TokenPattern.MatchString(t)
	case FieldMissingness:
		return missingWords[strings.ToLower(t)]
	case FieldValueUnit:
		m := valueShape.FindStringSubmatch(t)
		if m == nil {
			return false
		}
		if m[1] != "" && !currencies[m[1]] {
			return false
		}
		return m[3] == "" || units[strings.ToLower(m[3])]
	case FieldMarket:
		return markets[t]
	case FieldJurisdictionSource:
		return t == "chosen" || t == "detected" || t == "default"
	case FieldCitation:
		return citationShape.MatchString(t)
	}
	return false
}

// Report counts what one compilation did. It holds no values.
type Report struct {
	NEREnabled         bool // the local entity recognizer was attached for this compilation
	Replaced           map[Class]int
	TypedFallbacks     int // a typed field failed its shape and was scanned as free text
	AmbiguousPreserved int
	NERSuppressed      int
	// PartyColumnsLeftOut counts texts whose untyped tables had supplier or
	// contact columns left out instead of being refused.
	PartyColumnsLeftOut int
}

// Projector projects values into one case-version vocabulary. It is created by
// Service.Compile for the duration of one build function and must not be used
// afterwards. Not safe for concurrent use.
type Projector struct {
	scope  Scope
	ctx    context.Context
	vocab  *Vocab
	det    *Detector
	inv    *Inventory
	rep    Report
	groups map[string]bool
	rebase map[string]string
}

func newProjector(ctx context.Context, v *Vocab, d *Detector) *Projector {
	return &Projector{ctx: ctx, vocab: v, det: d, inv: NewInventory(), rep: Report{Replaced: map[Class]int{}, NEREnabled: d.HasNER()}}
}

// Inventory is the set of entities this case already says are private
// (company, supplier and contact fields the caller read). Add them before
// projecting text so every other mention is replaced, case-insensitively.
func (p *Projector) Inventory() *Inventory { return p.inv }

// SeedKnown adds every value this context already tokenized to the inventory,
// so another spelling of a known entity (case, spacing) is replaced by its
// existing token. The raw-send guard calls it before projecting text that
// appeared after the case was compiled; the values never leave the package.
func (p *Projector) SeedKnown() {
	for _, e := range p.vocab.snapshotEntries() {
		if e.Class == ClassPlantID || e.Class == ClassGroup {
			continue
		}
		p.inv.Add(e.Class, e.Value)
	}
}

// Known is how many values this context holds right now, including those
// minted during this build. The guard re-projects until it stops growing.
func (p *Projector) Known() int { return p.vocab.Len() }

// AllowFunctionalIDs registers the closed set of trusted functional
// identifiers (operation and capability groups from the product template,
// trade-agreement codes). Only a registered value is preserved as a
// FieldFunctionalID; any other non-empty value is tokenized (class
// ClassGroup, one token per value), so a supplier or person name cannot hide
// in a group field. Callers seed it ONLY from trusted, server-owned sets (the
// planner template of the case's family, a fixed enum); never register a value
// that came from the user's own product, file or request as if it were trusted.
func (p *Projector) AllowFunctionalIDs(ids ...string) {
	if p.groups == nil {
		p.groups = map[string]bool{}
	}
	for _, id := range ids {
		if validTyped(FieldFunctionalID, id) {
			p.groups[id] = true
		}
	}
}

// Token returns the token for a private structured value, for callers that
// know a field's class by schema.
//
// A plant ID that is a country code ("id" for Indonesia) names no one and stays
// as it is: as a token it would also replace every "id" field name.
func (p *Projector) Token(class Class, value string) (string, error) {
	if tok, ok := p.rebase[value]; ok {
		e, valid := p.vocab.byTokenLookup(tok)
		if !valid || e.Class != class {
			return "", ErrUnknownToken
		}
		return tok, nil
	}
	if TokenPattern.MatchString(value) {
		if e, ok := p.vocab.byTokenLookup(value); ok && e.Class == class {
			return value, nil
		}
		return "", ErrUnknownToken
	}
	if class == ClassPlantID {
		if domain.ISOCountry(value) {
			return value, nil
		}
	}
	t, err := p.vocab.Token(class, value)
	if err == nil {
		p.rep.Replaced[class]++
	}
	return t, err
}

// Text projects one string. A valid typed value passes unchanged; anything
// else is detected and its confidential spans replaced by tokens.
func (p *Projector) Text(f Field, s string) (string, error) {
	return p.text(f, s, true)
}

// ServerText projects text the server wrote (instructions, tool and schema
// text) with the ordinary detector but without the untyped-tabular refusal,
// which is for text a client or a model supplied. Never call it with client,
// file or model text.
func (p *Projector) ServerText(f Field, s string) (string, error) {
	return p.text(f, s, false)
}

// text is Text; refuse applies the untyped-tabular refusal. The typed table
// path passes false for the cells it projects itself.
func (p *Projector) text(f Field, s string, refuse bool) (string, error) {
	s = TokenPattern.ReplaceAllStringFunc(s, func(tok string) string {
		if next, ok := p.rebase[tok]; ok {
			return next
		}
		return tok
	})
	if s == "" {
		return "", nil
	}
	if f != FieldFree {
		ok := validTyped(f, s)
		if f == FieldFunctionalID {
			ok = ok && p.groups[strings.TrimSpace(s)]
			if !ok {
				if strings.TrimSpace(s) == "" {
					return s, nil
				}
				// An unregistered functional id is user data. It is never
				// passed raw and never left to the free-text detector (a
				// lowercase private label has no detectable shape): it gets
				// one token per value across every field and reference.
				p.rep.TypedFallbacks++
				return p.Token(ClassGroup, s)
			}
		} else if ok && f != FieldCountry && f != FieldTradeAgreement && p.inv.Contains(s) {
			ok = false // a known private entity never passes as a typed value
		}
		if ok {
			return s, nil
		}
		p.rep.TypedFallbacks++
	}
	for _, tok := range TokenPattern.FindAllString(s, -1) {
		if _, known := p.vocab.byTokenLookup(tok); !known {
			return "", ErrUnknownToken // a token this context did not mint is forged or from another context
		}
	}
	var pol *tabularPolicy
	if refuse {
		pol = p.tabularPolicy()
	}
	res, err := p.det.detect(p.ctx, s, p.inv, pol)
	if errors.Is(err, ErrTabularParty) && !jsonText(s) {
		// Leave a table's supplier and contact columns out rather than refuse
		// the whole text (tabular_drop.go); what cannot be is still refused.
		if kept, dropped, ok := dropPartyDetails(s); ok && dropped {
			pol = p.tabularPolicy()
			s = kept
			res, err = p.det.detect(p.ctx, s, p.inv, pol)
			if err == nil {
				p.rep.PartyColumnsLeftOut++
			}
		}
	}
	if err != nil {
		return "", err
	}
	p.rep.AmbiguousPreserved += res.Stats.AmbiguousPreserved
	p.rep.NERSuppressed += res.Stats.NERSuppressed
	out, err := Apply(s, res.Spans, func(c Class, raw string) (string, error) { return p.Token(c, raw) })
	if err == nil && pol != nil && pol.matched {
		p.registerOutput(out)
	}
	return out, err
}

// mapper abstracts the field walk shared by projection and restoration.
type mapper interface {
	text(f Field, s string) (string, error)
	plantID(s string) (string, error)
	plantName(name, country string) (string, error)
	plantRef(s string) (string, error)
}

func mapProduct(pr domain.Product, m mapper) (domain.Product, error) {
	out := pr
	var err error
	t := func(f Field, s string) string {
		if err != nil {
			return s
		}
		var r string
		r, err = m.text(f, s)
		return r
	}
	out.Name = t(FieldFree, pr.Name)
	out.Family = t(FieldFree, pr.Family)
	out.Description = t(FieldFree, pr.Description)
	out.HTS = t(FieldHTS, pr.HTS)
	out.Plants = make([]domain.Plant, len(pr.Plants))
	for i, pl := range pr.Plants {
		np := pl
		if err == nil {
			np.ID, err = m.plantID(pl.ID)
		}
		if err == nil {
			np.Name, err = m.plantName(pl.Name, pl.Country)
		}
		np.Country = t(FieldCountry, pl.Country)
		np.Capabilities = nil
		for _, c := range pl.Capabilities {
			np.Capabilities = append(np.Capabilities, t(FieldFunctionalID, c))
		}
		out.Plants[i] = np
	}
	out.Components = make([]domain.Component, len(pr.Components))
	for i, c := range pr.Components {
		nc := c
		nc.Name = t(FieldFree, c.Name)
		nc.MadeIn = t(FieldCountry, c.MadeIn)
		if c.Plant != "" && err == nil {
			nc.Plant, err = m.plantRef(c.Plant)
		}
		nc.Group = t(FieldFunctionalID, c.Group)
		nc.HTS = t(FieldHTS, c.HTS)
		nc.HTSAlternatives = nil
		for _, a := range c.HTSAlternatives {
			nc.HTSAlternatives = append(nc.HTSAlternatives, t(FieldHTS, a))
		}
		out.Components[i] = nc
	}
	out.Operations = make([]domain.Operation, len(pr.Operations))
	for i, o := range pr.Operations {
		no := o
		no.Name = t(FieldFree, o.Name)
		if err == nil {
			no.Plant, err = m.plantRef(o.Plant)
		}
		no.Group = t(FieldFunctionalID, o.Group)
		out.Operations[i] = no
	}
	if pr.Textile != nil {
		tx := *pr.Textile
		tx.KnitToShape = t(FieldFree, tx.KnitToShape)
		tx.TwoOrMoreComponents = t(FieldFree, tx.TwoOrMoreComponents)
		tx.CottonWool16 = t(FieldFree, tx.CottonWool16)
		tx.FabricOfWool = t(FieldFree, tx.FabricOfWool)
		tx.FibreForm = t(FieldFree, tx.FibreForm)
		out.Textile = &tx
	}
	if err != nil {
		return domain.Product{}, err
	}
	return out, nil
}

func mapCase(c domain.Case, m mapper) (domain.Case, error) {
	out := c
	var err error
	t := func(f Field, s string) string {
		if err != nil {
			return s
		}
		var r string
		r, err = m.text(f, s)
		return r
	}
	out.Facts = t(FieldFree, c.Facts)
	out.Exclude = nil
	for _, e := range c.Exclude {
		out.Exclude = append(out.Exclude, t(FieldCitation, e))
	}
	if c.Jurisdiction != nil {
		j := *c.Jurisdiction
		j.Code = t(FieldMarket, j.Code)
		j.Source = t(FieldJurisdictionSource, j.Source)
		j.Hint = t(FieldMarket, j.Hint)
		j.Cue = t(FieldFree, j.Cue)
		out.Jurisdiction = &j
	}
	if c.Japan != nil {
		j := *c.Japan
		j.Agreement = t(FieldTradeAgreement, j.Agreement)
		j.HS = t(FieldHTS, j.HS)
		out.Japan = &j
	}
	if c.Product != nil && err == nil {
		var p domain.Product
		p, err = mapProduct(*c.Product, m)
		out.Product = &p
	}
	if err != nil {
		return domain.Case{}, err
	}
	return out, nil
}

// projectMapper tokenizes private plant fields consistently so every graph
// reference resolves, and detects free text.
type projectMapper struct {
	p      *Projector
	plants map[string]string // raw plant id -> token
}

func (m *projectMapper) text(f Field, s string) (string, error) { return m.p.Text(f, s) }

func (m *projectMapper) plantID(s string) (string, error) {
	t, err := m.p.Token(ClassPlantID, s)
	if err == nil {
		m.plants[s] = t
	}
	return t, err
}

// plantName keeps a name that is just the plant's own country (typed
// provenance: the value is the plant's country); every other name is private.
// A name that already carries tokens of this context (a parts list's plant
// cell whose words were read as a company) is restored and tokenized whole.
func (m *projectMapper) plantName(name, country string) (string, error) {
	if name == "" {
		return "", nil
	}
	if n, ok := domain.KnownCountry(name); ok {
		if c, cok := domain.KnownCountry(country); cok && c == n {
			return name, nil
		}
	}
	if _, rebased := m.p.rebase[name]; !rebased && TokenPattern.MatchString(name) {
		if e, ok := m.p.vocab.byTokenLookup(name); !ok || e.Class != ClassPlantName {
			restored, err := m.p.restoreKnown(name)
			if err != nil {
				return "", err
			}
			name = restored
		}
	}
	return m.p.Token(ClassPlantName, name)
}

// restoreKnown replaces each token in s with the value this context minted
// it for; a token it did not mint is refused.
func (p *Projector) restoreKnown(s string) (string, error) {
	var err error
	out := TokenPattern.ReplaceAllStringFunc(s, func(tok string) string {
		if r, ok := p.rebase[tok]; ok {
			tok = r
		}
		e, ok := p.vocab.byTokenLookup(tok)
		if !ok {
			err = ErrUnknownToken
			return tok
		}
		return e.Value
	})
	return out, err
}

func (m *projectMapper) plantRef(s string) (string, error) {
	t, ok := m.plants[s]
	if !ok {
		return "", ErrDanglingRef
	}
	return t, nil
}

// Product projects a product graph. Plant IDs and names are replaced by
// random tokens and every component and operation reference is rewritten to
// the same token, so the graph stays consistent; countries, tariff codes,
// operation and capability groups and the process structure are preserved.
// The readable plant ids and the unkeyed name hashes of package bom are never
// reused as tokens.
func (p *Projector) Product(pr domain.Product) (domain.Product, error) {
	p.seedProductInventory(pr)
	return mapProduct(pr, &projectMapper{p: p, plants: map[string]string{}})
}

// Case projects the free text, product and cue fields of a case. Case.ID,
// Date and the jurisdiction code are server-minted or functional and pass
// unchanged.
func (p *Projector) Case(c domain.Case) (domain.Case, error) {
	if c.Product != nil {
		p.seedProductInventory(*c.Product)
	}
	return mapCase(c, &projectMapper{p: p, plants: map[string]string{}})
}

// seedProductInventory adds private plant names and ids so other mentions in
// free text are replaced too. A name equal to the plant's own country is not
// private and is not added; a name equal to a different country is added and
// will fail safely (ErrAmbiguousEntity) if it appears as free text.
func (p *Projector) seedProductInventory(pr domain.Product) {
	for _, pl := range pr.Plants {
		for _, v := range []struct {
			c Class
			s string
		}{{ClassPlantID, pl.ID}, {ClassPlantName, pl.Name}} {
			if n, ok := domain.KnownCountry(v.s); ok {
				if c, cok := domain.KnownCountry(pl.Country); cok && c == n {
					continue
				}
			}
			p.inv.Add(v.c, v.s)
		}
	}
}

// restoreMapper replaces tokens with the values of a view.
type restoreMapper struct{ v View }

func (m restoreMapper) text(_ Field, s string) (string, error) { return restoreString(m.v, s) }
func (m restoreMapper) plantID(s string) (string, error)       { return restoreString(m.v, s) }
func (m restoreMapper) plantName(n, _ string) (string, error)  { return restoreString(m.v, n) }
func (m restoreMapper) plantRef(s string) (string, error)      { return restoreString(m.v, s) }

func restoreString(v View, s string) (string, error) {
	var err error
	out := TokenPattern.ReplaceAllStringFunc(s, func(tok string) string {
		e, ok := v.value(tok)
		if !ok {
			err = ErrUnknownToken
			return tok
		}
		return e.Value
	})
	if err != nil {
		return "", err
	}
	return out, nil
}
