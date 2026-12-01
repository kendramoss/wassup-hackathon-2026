package confidential

import (
	"context"
	"errors"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// Span is a detected confidential value: byte offsets [Start,End) into the
// ORIGINAL source text (escape sequences included) and its class. A span never
// holds the value; the caller slices it from the source it passed in.
type Span struct {
	Start, End int
	Class      Class
	mixed      bool // recognizer hit that reads as a country plus product words
}

// Stats counts what a detection did, by class and by judgement call. It holds
// no values.
type Stats struct {
	ByClass            map[Class]int
	AmbiguousPreserved int // an entity-model hit equal to a valid country was kept as a country
	NERSuppressed      int // an entity-model hit was a generic material/agency term
}

// Detection is the result of Detector.Detect.
type Detection struct {
	Spans []Span
	Stats Stats
}

var (
	// ErrAmbiguousEntity: a private entity from the case's inventory has the
	// same spelling as a country and appears in free text, where typed
	// provenance cannot say which it is. The caller must refuse safely.
	ErrAmbiguousEntity = errors.New("confidential: private entity is indistinguishable from a country in free text")
	// ErrInputTooLarge: the text exceeds the detector's bound.
	ErrInputTooLarge = errors.New("confidential: input too large to analyse")
)

// DefaultMaxBytes bounds one detection.
const DefaultMaxBytes = 400_000

// Detector finds confidential spans in text. It combines bounded patterns and
// checksums, field-role cues, legal-suffix company names, the case's own
// inventory of known private entities and, if supplied, the local NER. Legal
// atoms (countries, tariff codes and editions, citations, amounts) shield only
// spans lying entirely inside them. Safe for concurrent use.
type Detector struct {
	ner      *NER
	MaxBytes int
}

// NewDetector returns a detector. ner may be nil (patterns, roles and
// inventory only).
func NewDetector(ner *NER) *Detector { return &Detector{ner: ner, MaxBytes: DefaultMaxBytes} }

// HasNER reports whether the local entity recognizer is attached.
func (d *Detector) HasNER() bool { return d.ner != nil }

// Inventory is the set of entities the case itself already says are private
// (company, supplier, contact and plant fields). Matching is case-insensitive,
// whitespace-flexible and bounded at word edges. Not safe for concurrent use.
type Inventory struct {
	items   []invItem
	skipped int
}

type invItem struct {
	class     Class
	re        *regexp.Regexp
	ambiguous bool
	words     []string // lower-case words of the value, for the product phrase rule
}

// Skipped counts values too short to match without flooding the text (a single
// character). They are reported, never silently ignored.
func (inv *Inventory) Skipped() int { return inv.skipped }

// NewInventory returns an empty inventory.
func NewInventory() *Inventory { return &Inventory{} }

// Add registers a private entity. A value spelled like a country is flagged
// ambiguous: free text containing it cannot be classified safely.
func (inv *Inventory) Add(class Class, value string) {
	re := inventoryRegexp(value)
	if re == nil {
		inv.skipped++
		return
	}
	_, isCountry := domain.KnownCountry(strings.Join(strings.Fields(norm.NFKC.String(value)), " "))
	inv.items = append(inv.items, invItem{class: class, re: re, ambiguous: isCountry, words: entityWords(norm.NFKC.String(value))})
}

// inventoryRegexp matches value case-insensitively, whitespace-flexibly and
// bounded at word edges; group 1 is the value. It returns nil for a value
// shorter than two characters.
func inventoryRegexp(value string) *regexp.Regexp {
	v := strings.Fields(norm.NFKC.String(value))
	if len(v) == 0 || len([]rune(strings.Join(v, " "))) < 2 {
		return nil
	}
	parts := make([]string, len(v))
	for i, w := range v {
		parts[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(` + strings.Join(parts, `\s+`) + `)(?:[^\p{L}\p{N}]|$)`)
}

// Contains reports whether text mentions a known, non-ambiguous private
// entity.
func (inv *Inventory) Contains(text string) bool {
	t := normalize(text).text
	for i := range inv.items {
		if !inv.items[i].ambiguous && inv.items[i].re.MatchString(t) {
			return true
		}
	}
	return false
}

type atomSpan struct{ s, e int }

var (
	reEmail    = regexp.MustCompile(`[\p{L}\p{N}._%+\-]+@[\p{L}\p{N}\-]+(?:\.[\p{L}\p{N}\-]+)+`)
	rePhoneIn  = regexp.MustCompile(`(?:\+|\b00)\d[\d ().\-]{6,18}\d`)
	rePhoneUS  = regexp.MustCompile(`\(?\b\d{3}\)?[ .\-]\d{3}[ .\-]\d{4}\b`)
	reURL      = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>"'\)\]]+`)
	reIPv4     = regexp.MustCompile(`\b(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\b`)
	reIPv6     = regexp.MustCompile(`[0-9A-Fa-f:.]{3,45}`)
	reTaxID    = regexp.MustCompile(`(?i:\b(?:tax[\s_\-]*(?:id|number|no\.?|identification[\s_\-]*number)|tin|ein|vat(?:[\s_\-]*(?:no\.?|number|id|reg\w*))?|gstin?|abn|cnpj|rfc|ssn|siret|ust-?id)(?:["']?\s+(?:is|has|have|was|example|number|no\.?)){0,3})["']?\s*[:#=.\-]?\s*["']?((?i:[A-Z0-9]{2,}(?:[ \-./]?[A-Z0-9]{2,}){0,3}))`)
	reIBAN     = regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,3})?\b`)
	reAcct     = regexp.MustCompile(`(?i:\b(?:account|acct|a/c|iban|routing|swift|bic)\b(?:[\s_]*(?:no\.?|number|#))?)["']?\s*[:#=.\-]?\s*["']?([A-Z0-9][A-Z0-9 \-]{5,32}[A-Z0-9])`)
	reAddress  = regexp.MustCompile(`\b\d{1,6}[A-Za-z]?\s+(?:[\p{L}'.\-]+\s+){0,3}?[\p{L}'.\-]+\s+(?:Street|St\.?|Road|Rd\.?|Avenue|Ave\.?|Lane|Ln\.?|Drive|Dr\.?|Way|Boulevard|Blvd\.?|Court|Ct\.?|Place|Pl\.?|Terrace|Close|Crescent|Strasse|Stra\x{df}e|Platz|Weg)\b(?:,?\s+[\p{L}'.\- ]{2,30}?,?\s+[A-Z]{2}\s?\d{3,6}(?:-\d{4})?|,?\s+\d{4,6}\s+\p{Lu}[\p{L} \-]{1,24})?`)
	rePOBox    = regexp.MustCompile(`(?i)\bP\.?\s?O\.?\s?Box\s+\d+`)
	reOrderA   = regexp.MustCompile(`\b(?:PO|SO|WO|RMA|INV|ORD)[\-# ]?[A-Z0-9][A-Z0-9\-]{3,}\b`)
	reOrderB   = regexp.MustCompile(`(?i:\b(?:purchase\s+order|order|invoice|po|shipment|tracking|booking|reference|ref)\b(?:\s*(?:number|no\.?|#))?)\s*[:#=]\s*([A-Z0-9][A-Z0-9\-/]{4,24})`)
	reMetaLn   = regexp.MustCompile(`(?im)^[ \t]*(?:author|last modified by|lastmodifiedby|owner|prepared by|signed by|manager|company name)[ \t]*[:=][ \t]*(\S[^\n]*?)[ \t]*$`)
	reMetaJS   = regexp.MustCompile(`(?i)"(?:author|last_modified_by|lastmodifiedby|owner|manager|company)"\s*:\s*"([^"\n]+)"`)
	reKeyRole  = regexp.MustCompile(`(?i)"(?:full_?name|contact(?:_?name)?|person_?name|requester|applicant|submitter|representative|signatory|signer|recipient|sender|attention|customer_?name|supplier_?contact)"\s*:\s*"([^"\n]{3,80})"`)
	reTitled   = regexp.MustCompile(`\b(?:Mr|Mrs|Ms|Miss|Dr|Prof)\.?\s+\p{Lu}[\p{L}'\-]+(?:\s+\p{Lu}[\p{L}'\-]+){0,2}`)
	reNameCue  = regexp.MustCompile(`(?i:\b(?:my name is|i am|i'm|this is|name|contact|attn|attention|signed|signed by|regards|sincerely|thanks|best regards|kind regards)\b)\s*[:,|]?\s*(\p{Lu}[\p{L}'\-]+(?:[ \t]+\p{Lu}[\p{L}'\-]+){1,3})`)
	reFromName = regexp.MustCompile(`\b(?:[Ff]rom|FROM)\s+(\p{Lu}[\p{L}'\-]+(?:\s+\p{Lu}[\p{L}'\-]+){1,2})\s*[,;]`)
	reCapsCue  = regexp.MustCompile(`(?i:\b(?:from|by|to|attn|attention|contact|signed|dear|regards|sincerely|cc|bill to|sold to|requester|applicant)\b)[:\s]+(\p{Lu}{3,}(?:-\p{Lu}{2,})*(?:[ \t]+\p{Lu}{3,}(?:-\p{Lu}{2,})*){1,2})`)
	reCompany  = regexp.MustCompile(`\p{Lu}[\p{L}&'\-]*(?:[ +]+(?:&[ +]+)?\p{Lu}[\p{L}&'\-]*){0,3}[ +,]+(?:S\.A\. de C\.V\.|S\.A\.S\.|S\.A\.|S\.L\.|S\.R\.L\.|S\.p\.A\.|N\.V\.|B\.V\.|A\.G\.|AG|GmbH|Co\.,?[ +]*Ltd\.?|Ltd\.?|Limited|LLC|L\.L\.C\.|LLP|Inc\.?|Incorporated|Corp\.?|Corporation|PLC|plc|Pty\.?[ +]Ltd\.?|Pte\.?[ +]Ltd\.?|Sdn\.?[ +]Bhd\.?|Oy|AB|A/S|ApS|K\.K\.|Co\.)`)

	reToken  = TokenPattern
	reHTS    = regexp.MustCompile(`\b\d{4}\.\d{2}(?:\.\d{2,4})?\b`)
	reCite   = regexp.MustCompile(`\b\d{1,2}\s*C\.?F\.?R\.?\s*(?:\x{a7}\s*)?\d+(?:\.\d+)*|\b(?:HQ|NY|NYL)\s?[A-Z]?\d{5,7}\b|\b[HNW]\d{6}\b`)
	reEdit   = regexp.MustCompile(`(?i)\bHTSUS\s+\d{4}(?:\s+(?:Revision|Rev\.?)\s+\d+)?`)
	reValue  = regexp.MustCompile(`\b(?:USD|EUR|GBP|JPY|CNY|MXN|CAD)\s?\d[\d,]*(?:\.\d+)?|\b\d[\d,]*(?:\.\d+)?\s?%|\b\d{4}-\d{2}-\d{2}\b|\b\d[\d,]*(?:\.\d+)?\s(?:units|pieces|pcs|kg|g|m|m2)\b`)
	reAgency = regexp.MustCompile(`(?i)\b(?:U\.S\.\s+)?Customs\s+and\s+Border\s+Protection\b|\bU\.S\.\s+Customs\b|\bHarmonized\s+Tariff\s+Schedule(?:\s+of\s+the\s+United\s+States)?\b|\bCourt\s+of\s+International\s+Trade\b|\bGeneral\s+Rules?\s+of\s+Interpretation\b`)
	reCAS    = regexp.MustCompile(`\b\d{2,7}-\d{2}-\d\b`)

	reCountries = func() *regexp.Regexp {
		names := append(domain.CountryTable(), "United States of America", "People's Republic of China", "Burma", "Myanmar", "Czech Republic", "Hong Kong", "Macau", "Russia", "Turkiye", "T\u00fcrkiye")
		sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
		q := make([]string, 0, len(names))
		for _, n := range names {
			if n == "UK" || n == "USA" {
				continue
			}
			q = append(q, regexp.QuoteMeta(n))
		}
		return regexp.MustCompile(`(?i)\b(?:` + strings.Join(q, "|") + `|UK|USA)\b`)
	}()

	leadingStop = map[string]bool{"supplier": true, "vendor": true, "buyer": true, "customer": true, "shipper": true, "consignee": true,
		"from": true, "to": true, "dear": true, "attn": true, "company": true, "manufacturer": true, "exporter": true, "importer": true,
		"the": true, "our": true, "your": true, "contact": true, "please": true, "hello": true, "hi": true, "at": true, "by": true, "and": true,
		"with": true, "for": true, "of": true, "per": true, "ask": true, "email": true, "call": true, "tell": true, "thanks": true, "regards": true, "sincerely": true}
)

var classPriority = map[Class]int{ClassEmail: 0, ClassURL: 1, ClassIP: 2, ClassBank: 3, ClassTaxID: 4, ClassPhone: 5,
	ClassOrderRef: 6, ClassAddress: 7, ClassMetadata: 8, ClassCompany: 9, ClassPerson: 10, ClassPlantName: 11, ClassPlantID: 12}

type nspan struct {
	s, e  int
	class Class
	inv   *invItem
	ner   bool
	// strong marks a span found through an explicit label (a tax, account or
	// order cue, a metadata role, a known private entity). A strong span is a
	// declared identifier, so a shape-only legal atom must not swallow it.
	strong bool
	// mixed marks a recognizer hit made only of country and product words.
	mixed bool
}

// Detect finds confidential spans in text. inv may be nil.
func (d *Detector) Detect(ctx context.Context, text string, inv *Inventory) (Detection, error) {
	return d.detect(ctx, text, inv, nil)
}

// detect is Detect with the optional untyped-tabular refusal (see tabular.go).
func (d *Detector) detect(ctx context.Context, text string, inv *Inventory, pol *tabularPolicy) (Detection, error) {
	if err := ctx.Err(); err != nil {
		return Detection{}, err
	}
	if len(text) > d.MaxBytes {
		return Detection{}, ErrInputTooLarge
	}
	n := normalizeSource(text)
	t := n.text
	if pol != nil && pol.refusesText(text, n) {
		return Detection{}, ErrTabularParty
	}

	var tokens, atoms, rulingLabels []atomSpan
	for _, m := range reToken.FindAllStringIndex(t, -1) {
		tokens = append(tokens, atomSpan{m[0], m[1]})
	}
	for _, m := range rePublicRulingLabel.FindAllStringIndex(t, -1) {
		rulingLabels = append(rulingLabels, atomSpan{m[0], m[1]})
	}
	for _, re := range []*regexp.Regexp{reHTS, reCite, reEdit, reValue, reCAS, reCountries, reAgency} {
		for _, m := range re.FindAllStringIndex(t, -1) {
			atoms = append(atoms, atomSpan{m[0], m[1]})
		}
	}

	var found []nspan
	add := func(s, e int, c Class) { found = append(found, nspan{s: s, e: e, class: c}) }
	group := func(re *regexp.Regexp, c Class, strong bool, ok func(string) bool) {
		for _, m := range re.FindAllStringSubmatchIndex(t, -1) {
			if m[2] < 0 || (ok != nil && !ok(t[m[2]:m[3]])) {
				continue
			}
			found = append(found, nspan{s: m[2], e: m[3], class: c, strong: strong})
		}
	}
	for _, m := range reEmail.FindAllStringIndex(t, -1) {
		add(m[0], m[1], ClassEmail)
	}
	for _, m := range rePhoneIn.FindAllStringIndex(t, -1) {
		if c := digitCount(t[m[0]:m[1]]); c >= 8 && c <= 15 {
			add(m[0], m[1], ClassPhone)
		}
	}
	for _, m := range rePhoneUS.FindAllStringIndex(t, -1) {
		add(m[0], m[1], ClassPhone)
	}
	for _, m := range reURL.FindAllStringIndex(t, -1) {
		add(m[0], m[0]+len(strings.TrimRight(t[m[0]:m[1]], ".,;:!?")), ClassURL)
	}
	for _, m := range reIPv4.FindAllStringIndex(t, -1) {
		if !dottedNeighbour(t, m[0], m[1]) {
			add(m[0], m[1], ClassIP)
		}
	}
	for _, m := range reIPv6.FindAllStringIndex(t, -1) {
		c := strings.Trim(t[m[0]:m[1]], ".")
		if strings.Count(c, ":") >= 2 {
			if a, err := netip.ParseAddr(c); err == nil && a.Is6() && (strings.Contains(c, "::") || strings.Count(c, ":") == 7) {
				add(m[0], m[0]+len(c), ClassIP)
			}
		}
	}
	for _, m := range reTaxID.FindAllStringSubmatchIndex(t, -1) {
		e := trimWordTail(t, m[2], m[3])
		if digitCount(t[m[2]:e]) >= 5 {
			found = append(found, nspan{s: m[2], e: e, class: ClassTaxID, strong: true})
		}
	}
	for _, m := range reIBAN.FindAllStringIndex(t, -1) {
		v := t[m[0]:m[1]]
		if ibanValid(v) || hasBankCue(t, m[0]) {
			add(m[0], m[1], ClassBank)
		}
	}
	group(reAcct, ClassBank, true, func(v string) bool { return digitCount(v) >= 6 })
	for _, re := range []*regexp.Regexp{reAddress, rePOBox} {
		for _, m := range re.FindAllStringIndex(t, -1) {
			add(m[0], m[1], ClassAddress)
		}
	}
	for _, m := range reOrderA.FindAllStringIndex(t, -1) {
		if digitCount(t[m[0]:m[1]]) >= 3 {
			add(m[0], m[1], ClassOrderRef)
		}
	}
	group(reOrderB, ClassOrderRef, true, func(v string) bool { return digitCount(v) >= 3 && !strings.Contains(v, ".") })
	group(reMetaLn, ClassMetadata, true, nil)
	group(reMetaJS, ClassMetadata, true, nil)
	group(reKeyRole, ClassPerson, false, func(v string) bool { _, c := domain.KnownCountry(v); return !c && digitCount(v) == 0 })
	found = append(found, labelledRoles(t)...)
	found = append(found, csvRoles(t)...)
	found = append(found, htmlRoles(t)...)
	ocr, ocrErr := ocrRoles(maskSheets(t, n.sheetArea))
	if ocrErr != nil {
		return Detection{}, ocrErr
	}
	found = append(found, ocr...)
	found = append(found, sheetRoles(n)...)
	for _, m := range reTitled.FindAllStringIndex(t, -1) {
		add(m[0], m[1], ClassPerson)
	}
	group(reNameCue, ClassPerson, false, nil)
	group(reFromName, ClassPerson, false, func(v string) bool {
		_, c := domain.KnownCountry(v)
		return !c && !allTradeWords(v) && !mixedCountryTrade(v)
	})
	group(reCapsCue, ClassPerson, false, func(v string) bool {
		_, c := domain.KnownCountry(v)
		return !c && !allTradeWords(v) && !mixedCountryTrade(v)
	})
	for _, m := range reCompany.FindAllStringIndex(t, -1) {
		s, e := trimLeadingStop(t, m[0], m[1])
		if e < len(t) {
			if r, _ := utf8.DecodeRuneInString(t[e:]); unicode.IsLetter(r) || unicode.IsDigit(r) {
				continue
			}
		}
		if s < e {
			add(s, e, ClassCompany)
		}
	}

	var stats Stats
	if d.ner != nil {
		sp, sup, err := d.ner.find(ctx, t)
		if err != nil {
			return Detection{}, err
		}
		if view, changed := maskIdentifiers(t, found); changed {
			more, _, err := d.ner.find(ctx, view)
			if err != nil {
				return Detection{}, err
			}
			sp = append(sp, more...)
		}
		stats.NERSuppressed = sup
		for _, x := range sp {
			s0, e0 := trimLeadingStop(t, x.Start, x.End)
			if s0 < e0 {
				found = append(found, nspan{s: s0, e: e0, class: x.Class, ner: true, mixed: x.mixed})
			}
		}
	}
	if inv != nil {
		for i := range inv.items {
			it := &inv.items[i]
			for pos := 0; pos <= len(t); {
				m := it.re.FindStringSubmatchIndex(t[pos:])
				if m == nil {
					break
				}
				if it.ambiguous {
					return Detection{}, ErrAmbiguousEntity
				}
				found = append(found, nspan{s: pos + m[2], e: pos + m[3], class: it.class, inv: it, strong: true})
				pos += m[3]
			}
		}
	}

	kept := found[:0:0]
	var strongSpans []atomSpan
	for _, f := range found {
		if f.strong {
			strongSpans = append(strongSpans, atomSpan{f.s, f.e})
		}
	}
	var groups map[string]bool
	if taint != nil {
		groups = taint.groups
	}
	for _, f0 := range productPhrases(t, combineNER(found, strongSpans), inv, groups, strongSpans, &stats) {
		if f0.ner && !overlapsAny(f0, strongSpans) && (technicalDescriptor(t[f0.s:f0.e]) || fullyInside(f0, rulingLabels)) {
			_, party := partyRoleBefore(t, f0.s)
			if !party && !reCueTail.MatchString(strings.TrimRight(t[:f0.s], " ")) {
				stats.NERSuppressed++
				continue
			}
		}
		if f0.mixed && descriptorContext(t, f0.s, f0.e) {
			stats.NERSuppressed++
			continue
		}
		for _, f := range subtractTokens(t, f0, tokens) {
			if !f.strong && fullyInside(f, atoms) {
				if f.ner {
					stats.AmbiguousPreserved++
				}
				continue
			}
			kept = append(kept, f)
		}
	}
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].s != kept[j].s {
			return kept[i].s < kept[j].s
		}
		return kept[i].e > kept[j].e
	})
	var out []Span
	for _, f := range kept {
		a, b := n.source(f.s, f.e)
		for _, piece := range subtractFixed(a, b, n.fixed) {
			if piece.s < piece.e {
				out = append(out, Span{Start: piece.s, End: piece.e, Class: f.class})
			}
		}
	}
	out = Merge(out)
	stats.ByClass = map[Class]int{}
	for _, s := range out {
		stats.ByClass[s.Class]++
	}
	return Detection{Spans: out, Stats: stats}, nil
}

// maskIdentifiers returns t with every span already found by the pattern,
// role and inventory detectors replaced by a same-length neutral bracketed
// placeholder. A raw identifier (an e-mail address, an ID) beside a name changes
// how the statistical recognizer tokenizes the name and can hide it, while the
// same name beside an already-projected placeholder is recognised. Running the
// recognizer on this view as well makes the verdict independent of whether the
// neighbouring identifier has been projected yet. Offsets are preserved, so
// spans found in the view apply to t unchanged.
func maskIdentifiers(t string, found []nspan) (string, bool) {
	b := []byte(t)
	changed := false
	for _, f := range found {
		if f.s < 0 || f.e > len(b) || f.s >= f.e {
			continue
		}
		for i := f.s; i < f.e; i++ {
			c := byte('e')
			if i == f.s && f.e-f.s >= 3 {
				c = '['
			} else if i == f.e-1 && f.e-f.s >= 3 {
				c = ']'
			}
			if b[i] != c {
				b[i] = c
				changed = true
			}
		}
	}
	return string(b), changed
}

// Merge unions overlapping spans; the more specific class wins.
func Merge(spans []Span) []Span {
	s := append([]Span(nil), spans...)
	sort.Slice(s, func(i, j int) bool {
		if s[i].Start != s[j].Start {
			return s[i].Start < s[j].Start
		}
		return s[i].End > s[j].End
	})
	var out []Span
	for _, x := range s {
		if k := len(out) - 1; k >= 0 && x.Start < out[k].End {
			if x.End > out[k].End {
				out[k].End = x.End
			}
			if classPriority[x.Class] < classPriority[out[k].Class] {
				out[k].Class = x.Class
			}
			continue
		}
		out = append(out, x)
	}
	return out
}

// Apply rewrites src, replacing each span with repl(class, rawValue). Spans
// must be sorted, non-overlapping and inside src (Detect's output is).
func Apply(src string, spans []Span, repl func(Class, string) (string, error)) (string, error) {
	var b strings.Builder
	pos := 0
	for _, s := range spans {
		if s.Start < pos || s.End > len(src) || s.Start >= s.End {
			return "", errors.New("confidential: spans are not ordered inside the source")
		}
		r, err := repl(s.Class, src[s.Start:s.End])
		if err != nil {
			return "", err
		}
		b.WriteString(src[pos:s.Start])
		b.WriteString(r)
		pos = s.End
	}
	b.WriteString(src[pos:])
	return b.String(), nil
}

func overlapsAny(f nspan, xs []atomSpan) bool {
	for _, x := range xs {
		if f.s < x.e && x.s < f.e {
			return true
		}
	}
	return false
}

func fullyInside(f nspan, xs []atomSpan) bool {
	for _, x := range xs {
		if f.s >= x.s && f.e <= x.e {
			return true
		}
	}
	return false
}

func digitCount(s string) int {
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n
}

func dottedNeighbour(t string, s, e int) bool {
	if s >= 2 && t[s-1] == '.' && t[s-2] >= '0' && t[s-2] <= '9' {
		return true
	}
	return e+1 < len(t) && t[e] == '.' && t[e+1] >= '0' && t[e+1] <= '9'
}

func hasBankCue(t string, at int) bool {
	lo := at - 24
	if lo < 0 {
		lo = 0
	}
	w := strings.ToLower(t[lo:at])
	return strings.Contains(w, "iban") || strings.Contains(w, "account") || strings.Contains(w, "bank")
}

func ibanValid(v string) bool {
	s := strings.ToUpper(strings.ReplaceAll(v, " ", ""))
	if len(s) < 15 || len(s) > 34 {
		return false
	}
	s = s[4:] + s[:4]
	rem := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			rem = (rem*10 + int(r-'0')) % 97
		case r >= 'A' && r <= 'Z':
			rem = (rem*100 + int(r-'A') + 10) % 97
		default:
			return false
		}
	}
	return rem == 1
}

// trimLeadingStop drops leading role words ("Supplier", "The") from a company
// match so only the name and its legal suffix remain.
func trimLeadingStop(t string, s, e int) (int, int) {
	for s < e {
		i := s
		for i < e && !(t[i] == ' ' || t[i] == '+') {
			i++
		}
		if i >= e || !leadingStop[strings.ToLower(t[s:i])] {
			break
		}
		for i < e && (t[i] == ' ' || t[i] == '+') {
			i++
		}
		s = i
	}
	return s, e
}

// csvRoles reads a delimited table whose first line is a header and returns
// the cells of columns the header names as person or company roles. A header
// is a role cue, not a whitelist: other columns are still scanned by every
// detector.
func csvRoles(t string) []nspan {
	first := strings.IndexByte(t, '\n')
	if first < 0 {
		return nil
	}
	var sep byte
	var roles map[int]Class
	for _, candidate := range []byte{'\t', ',', '|'} {
		header := tableCells(t[:first], candidate)
		if len(header) < 2 {
			continue
		}
		matches := map[int]Class{}
		headerLike := 0
		for i, h := range header {
			if c, ok := tablePartyRole(t[h.s:h.e]); ok {
				matches[i] = c
			}
			if headerCell(t[h.s:h.e]) {
				headerLike++
			}
		}
		// Two cells are a table header only when both read as column
		// labels; "Customer, please see the notes" is prose.
		if len(header) == 2 && headerLike < 2 {
			continue
		}
		if len(matches) > len(roles) {
			sep, roles = candidate, matches
		}
	}
	if len(roles) == 0 {
		return nil
	}
	var out []nspan
	pos := first + 1
	for _, line := range strings.SplitAfter(t[pos:], "\n") {
		body := strings.TrimRight(line, "\r\n")
		for col, field := range tableCells(body, sep) {
			if c, ok := roles[col]; ok {
				raw := body[field.s:field.e]
				if v, ok := roleCellValue(raw, c); ok {
					off := pos + field.s + strings.Index(raw, v)
					out = append(out, nspan{s: off, e: off + len(v), class: c, strong: true})
				}
			}
		}
		pos += len(line)
	}
	return out
}

// roleCellValue returns the value of a cell in a person/company column, or
// false for an empty cell, a country, an OCR missing-value marker or text that
// cannot be a name.
func roleCellValue(raw string, c Class) (string, bool) {
	v := strings.Trim(strings.TrimSpace(raw), `"'`)
	if v == "" || v == "(blank)" || v == "[unclear]" || !hasLetter(v) {
		return "", false
	}
	if _, isCountry := domain.KnownCountry(v); isCountry {
		return "", false
	}
	return v, c == ClassCompany || digitCount(v) == 0
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// headerCell reports whether a cell reads as a column label: at most three
// short words and no sentence punctuation.
func headerCell(cell string) bool {
	v := strings.Trim(strings.TrimSpace(cell), `"'|`)
	if v == "" || len(v) > 32 || strings.ContainsAny(v, ".!?") {
		return false
	}
	return len(strings.Fields(v)) <= 3 && hasLetter(v)
}

// suffixOnlyField reports whether the next comma-separated field is just a
// legal suffix, as in "Mirkwell Co., Ltd.": the comma belongs to the name.
func suffixOnlyField(rest string) bool {
	f := rest
	if i := strings.IndexByte(rest, ','); i >= 0 {
		f = rest[:i]
	}
	switch strings.ToLower(strings.TrimSpace(f)) {
	case "ltd", "ltd.", "inc", "inc.", "llc", "co.", "limited", "corp.", "corp", "l.l.c.", "plc", "gmbh":
		return true
	}
	return false
}

// subtractTokens removes the ranges of token-shaped strings from a span. A
// token-shaped string in the source is never trusted to hide its neighbours:
// the parts of the span outside it are still detected. Pieces with no letter
// or digit are dropped.
func subtractTokens(t string, f nspan, tokens []atomSpan) []nspan {
	if !overlapsAny(f, tokens) {
		return []nspan{f}
	}
	cur := f.s
	var out []nspan
	piece := func(a, b int) {
		for a < b && strings.ContainsRune(" \t\r\n,;:|\"'()[]{}", rune(t[a])) {
			a++
		}
		for b > a && strings.ContainsRune(" \t\r\n,;:|\"'()[]{}", rune(t[b-1])) {
			b--
		}
		if b-a >= 2 && strings.IndexFunc(t[a:b], func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
			g := f
			g.s, g.e = a, b
			out = append(out, g)
		}
	}
	for _, tk := range tokens {
		if tk.e <= cur || tk.s >= f.e {
			continue
		}
		if tk.s > cur {
			piece(cur, tk.s)
		}
		if tk.e > cur {
			cur = tk.e
		}
	}
	if cur < f.e {
		piece(cur, f.e)
	}
	return out
}

// trimWordTail drops trailing separator-delimited words that carry no digit
// from t[s:e], so a case-insensitive identifier value does not swallow the
// prose that follows it.
func trimWordTail(t string, s, e int) int {
	for e > s {
		i := e
		for i > s && !strings.ContainsRune(" -./", rune(t[i-1])) {
			i--
		}
		if digitCount(t[i:e]) > 0 {
			return e
		}
		e = i
		for e > s && strings.ContainsRune(" -./", rune(t[e-1])) {
			e--
		}
	}
	return e
}

// combineNER decides which entity-model hits survive next to declared (strong)
// spans. A hit fully inside a declared span adds nothing and is dropped. A
// hit that extends beyond one is KEPT: Merge unions the two, so the remainder
// of the entity (a surname or company prefix the case inventory did not list)
// is redacted too. Legal-atom shielding is applied later and, for entity-model
// hits, only when the hit lies wholly inside an atom.
func combineNER(found []nspan, strong []atomSpan) []nspan {
	var out []nspan
	for _, f := range found {
		if f.ner && fullyInside(f, strong) {
			continue
		}
		out = append(out, f)
	}
	return out
}

var reCueTail = regexp.MustCompile(`(?i)\b(?:my name is|i am|i'm|this is|contact|attn|attention|signed by|signed|regards|sincerely|thanks|ask|email|call|tell|dear|hello|hi|requester|applicant|submitter|representative)\W*$`)

// descriptorContext reports whether a country-plus-product phrase sits where
// an origin or material descriptor sits: a whole cell, list item or labelled
// line, bounded by delimiters on both sides, with no person cue immediately
// before it. A phrase inside a sentence ("Jordan Steel will call"), after a
// person cue, or matched by an inventory or labelled span is not a
// descriptor. Everything else keeps the recognizer's person reading.
func descriptorContext(t string, s, e int) bool {
	before := strings.TrimRight(t[:s], " ")
	_, party := partyRoleBefore(t, s)
	if reCueTail.MatchString(before) || party {
		return false
	}
	if len(before) > 0 && !cellBoundary(before, len(before)-1) {
		return false
	}
	for e < len(t) && t[e] == ' ' {
		e++
	}
	return e == len(t) || cellBoundary(t, e) || t[e] == '.'
}
