package extract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/bom"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
)

// FactsMarker starts the block of an uploaded document's own facts that a
// prediction may carry after the rendered product facts.
const FactsMarker = "SOURCED DOCUMENT FACTS"

const (
	maxFactsBlockRunes = 3000
	maxDocTextRunes    = 1500
)

// CostUnclear says why a part's unit cost did not become a group cost, so
// nothing is dropped silently and no number is guessed.
type CostUnclear struct {
	File   int    `json:"file"`
	Sheet  int    `json:"sheet"`
	Row    int    `json:"row"`
	Reason string `json:"reason"`
}

var codeLike = regexp.MustCompile(`^[0-9]{4}(?:[. ]?[0-9]{2}){0,3}$`)

var tokenName = regexp.MustCompile(`^\[[A-Z][A-Z0-9]*_[A-Za-z0-9]+\]$`)

var nonUSD = regexp.MustCompile(`(?i)(\b(eur|gbp|jpy|cny|rmb|cad|aud|chf|inr|krw|twd|vnd|thb|mxn|myr|sgd|hkd|nzd|brl|sek|nok|dkk|pln|czk|euro)\b|[€£¥₹₩])`)
var usd = regexp.MustCompile(`(?i)(\busd\b|us\$|\$|us dollar)`)

// costCurrencyOK is true only for a unit cost column that says USD. A named
// other currency, or no currency at all, is not USD to guess.
func costCurrencyOK(label string) bool { return usd.MatchString(label) && !nonUSD.MatchString(label) }

var eachUnits = map[string]bool{"pcs": true, "pc": true, "ea": true, "each": true, "unit": true, "units": true, "piece": true, "pieces": true, "set": true, "sets": true, "no": true, "nos": true}

// Join links the document's part rows to the draft by exact name: a row is
// used only when its name is the name of exactly one draft component and of no
// other row. It sets that component's own HTS (the code as written; its
// edition stays in the sourced facts) and adds the yearly cost of the part,
// quantity x unit cost x annual units, to its group and plant, when the draft
// has a template group and a plant for it. Every other row with a unit cost is
// listed with its reason. Private-token names are never joined.
func (sf *SheetFacts) Join(d *Draft) {
	if sf == nil || len(sf.Parts) == 0 {
		return
	}
	byName := map[string][]int{}
	for i, p := range sf.Parts {
		byName[p.Name] = append(byName[p.Name], i)
	}
	comps := map[string][]int{}
	// Keyed by the name as a fact keeps it (cut at bom.MaxFactValueRunes), so
	// a long name still joins; two names alike in their kept part are a
	// duplicate and never join.
	for i, c := range d.Product.Components {
		comps[bom.ClipFact(c.Name)] = append(comps[bom.ClipFact(c.Name)], i)
	}
	// Operation rows (final assembly, #1328) join the draft's operations by
	// name the same way; their cost goes to the operation's group and plant.
	ops := map[string][]int{}
	for i, o := range d.Product.Operations {
		ops[bom.ClipFact(o.Name)] = append(ops[bom.ClipFact(o.Name)], i)
	}
	plantCountry := map[string]string{}
	for _, pl := range d.Product.Plants {
		plantCountry[pl.ID] = pl.Country
	}
	_, hasQty := sf.Labels["qty"]
	_, hasCost := sf.Labels["unit_cost"]
	costs := map[string]map[string]float64{}
	for i, p := range sf.Parts {
		why := func(r string) {
			if hasCost {
				sf.CostUnclear = append(sf.CostUnclear, CostUnclear{File: p.File, Sheet: p.Sheet, Row: p.Row, Reason: r})
			}
		}
		has := func(list []string, k string) bool {
			for _, x := range list {
				if x == k {
					return true
				}
			}
			return false
		}
		in := comps
		if p.Operation {
			in = ops
		}
		switch {
		case tokenName.MatchString(p.Name):
			why("part name is private, not joined")
			continue
		case len(byName[p.Name]) > 1:
			why("duplicate part name in the document")
			continue
		case len(in[p.Name]) == 0:
			why("part is not in the draft")
			continue
		case len(in[p.Name]) > 1:
			why("duplicate part name in the draft")
			continue
		}
		var c *domain.Component
		if p.Operation {
			// A stand-in: an operation has no code of its own to set.
			o := d.Product.Operations[ops[p.Name][0]]
			c = &domain.Component{Name: o.Name, Group: o.Group, Plant: o.Plant, MadeIn: plantCountry[o.Plant]}
		} else {
			c = &d.Product.Components[comps[p.Name][0]]
		}
		if p.HTS != "" && !has(p.Unclear, "hts") && codeLike.MatchString(p.HTS) {
			c.HTS = p.HTS
		}
		if !hasCost {
			continue
		}
		switch {
		case p.UnitCost == "" || has(p.Missing, "unit_cost"):
			why("unit cost not given")
		case has(p.Unclear, "unit_cost"):
			why("unit cost is not a plain number")
		case !costCurrencyOK(sf.Labels["unit_cost"]):
			why("currency is not stated as USD in the unit cost column")
		case sf.AnnualUnits <= 0:
			why("annual units not given")
		case hasQty && !p.Operation && (p.Qty == "" || has(p.Missing, "qty")): // an operation is done once a unit
			why("quantity not given")
		case hasQty && has(p.Unclear, "qty"):
			why("quantity is not a plain number")
		case p.Unit != "" && !eachUnits[strings.ToLower(strings.Trim(p.Unit, ". "))]:
			why("unit " + p.Unit + " is not a count of parts")
		case c.Group == "" || c.Plant == "":
			why("draft part has no operation group or plant")
		default:
			qty := 1.0
			if hasQty && p.Qty != "" {
				qty, _ = bom.Amount(p.Qty)
			}
			unit, _ := bom.Amount(p.UnitCost)
			v := qty * unit * sf.AnnualUnits
			if math.IsInf(v, 0) || math.IsNaN(v) {
				why("cost is too large")
				continue
			}
			sf.Parts[i].Costed = true
			sf.Parts[i].CostGroup, sf.Parts[i].CostCountry = c.Group, c.MadeIn
			if v == 0 {
				continue // a valid zero: the part costs nothing, no bucket is made for it
			}
			if costs[c.Group] == nil {
				costs[c.Group] = map[string]float64{}
			}
			costs[c.Group][c.Plant] += v
			// The same part at the other plants the file names (#1328): the
			// group keeps the part's, the plant is the draft's plant of that
			// name. A column for the part's own plant does not add to it.
			for _, pc := range p.CostAt {
				plant := plantFor(d.Product.Plants, pc)
				if plant == "" || plant == c.Plant {
					continue
				}
				u, ok := bom.Amount(pc.UnitCost)
				if w := qty * u * sf.AnnualUnits; ok && !math.IsInf(w, 0) && !math.IsNaN(w) && w > 0 {
					costs[c.Group][plant] += w
				}
			}
		}
	}
	if len(costs) > 0 {
		if d.Economics == nil {
			d.Economics = &planner.Economics{Illustrative: true}
		}
		d.Economics.GroupCosts = costs
		if d.EconomicsSources == nil {
			d.EconomicsSources = map[string]string{}
		}
		d.EconomicsSources["group_costs"] = "file"
	}
}

// FactsBlock writes the document's own facts for the prediction: each
// part row's quantity, unit, unit cost, tariff code and edition exactly as
// written (zero kept; a labelled cell left empty or not a plain value is
// marked), the annual denominators, and what a PDF or photo's local reading
// states. facts is the prepared text of the source. The block is bounded.
func (sf *SheetFacts) FactsBlock(facts string) (string, []string) {
	var b strings.Builder
	var cut []string
	lbl := func(k, d string) string {
		if sf != nil && sf.Labels[k] != "" {
			return sf.Labels[k]
		}
		return d
	}
	if sf != nil {
		for _, p := range sf.Parts {
			var f []string
			part := func(k, label, v string) {
				switch {
				case v == "" && contains(p.Missing, k):
					f = append(f, label+" not given")
				case v == "":
				case contains(p.Unclear, k):
					f = append(f, fmt.Sprintf("%s %q (unclear)", label, v))
				default:
					f = append(f, label+" "+v)
				}
			}
			q := p.Qty
			if q != "" && p.Unit != "" && !contains(p.Unclear, "qty") {
				q += " " + p.Unit
			} else if p.Unit != "" {
				f = append(f, "unit "+p.Unit)
			}
			if p.Operation {
				continue // model input is unchanged: operations were never listed (#1328)
			}
			part("qty", "quantity", q)
			part("unit_cost", "unit cost ("+lbl("unit_cost", "Unit cost")+")", p.UnitCost)
			part("hts", "HTS", p.HTS)
			part("edition", "edition", p.Edition)
			if len(f) == 0 {
				continue
			}
			fmt.Fprintf(&b, "Row %d (file %d, sheet %d) %s: %s.\n", p.Row, p.File, p.Sheet, p.Name, strings.Join(f, "; "))
			if utf8.RuneCountInString(b.String()) > maxFactsBlockRunes {
				b.WriteString("More rows were omitted.\n")
				cut = append(cut, fmt.Sprintf("later spreadsheet rows were left out after the first %d characters", maxFactsBlockRunes))
				break
			}
		}
		if sf.Truncated {
			cut = append(cut, fmt.Sprintf("only the first %d spreadsheet rows were read", MaxFactParts))
		}
		if sf.AnnualUnits > 0 {
			fmt.Fprintf(&b, "Annual units %v; a unit cost is the cost of one part per finished unit.\n", sf.AnnualUnits)
		}
		if sf.UnitPrice > 0 {
			fmt.Fprintf(&b, "Unit price %v per finished unit.\n", sf.UnitPrice)
		}
	}
	if doc, was := documentText(facts); doc != "" {
		b.WriteString("Document text as read locally (may contain reading errors):\n" + doc + "\n")
		if was {
			cut = append(cut, fmt.Sprintf("the PDF or photo text was cut at %d characters", maxDocTextRunes))
		}
	}
	if b.Len() == 0 {
		return "", nil
	}
	return FactsMarker + " (as written in the uploaded document, not inferred; \"not given\" and \"unclear\" mark what it left empty or unreadable)\n" + strings.TrimRight(b.String(), "\n") + "\n", cut
}

func contains(list []string, k string) bool {
	for _, x := range list {
		if x == k {
			return true
		}
	}
	return false
}

var pageHeader = regexp.MustCompile(`(?m)^=== FILE \d+ (PAGE|SHEET) \d+ ===$`)

// documentText is the text of the PDF and photo pages in a prepared source,
// bounded. Spreadsheet sheets are carried as part facts instead.
func documentText(facts string) (string, bool) {
	locs := pageHeader.FindAllStringSubmatchIndex(facts, -1)
	var b strings.Builder
	for k, l := range locs {
		if facts[l[2]:l[3]] != "PAGE" {
			continue
		}
		end := len(facts)
		if k+1 < len(locs) {
			end = locs[k+1][0]
		}
		b.WriteString(strings.TrimSpace(facts[l[0]:end]) + "\n")
	}
	out := strings.TrimSpace(b.String())
	if r := []rune(out); len(r) > maxDocTextRunes {
		return string(r[:maxDocTextRunes]) + "\n(cut)", true
	}
	return out, false
}

// ProductFingerprint is the canonical shape of what a prediction reads from
// a product: its parts, countries, plants, groups, operations and tariff codes
// (a changed code must not sit beside the document's old code and edition).
// Names and money are not part of it. The server compares it between
// the stored draft and a request; a client value is never trusted.
func ProductFingerprint(p domain.Product) string {
	type comp struct{ N, M, P, G, H string }
	type op struct{ N, P, G string }
	type plant struct {
		I, N, C string
		K       []string
	}
	var v struct {
		C  []comp
		O  []op
		Pl []plant
		H  string
	}
	v.H = p.HTS
	for _, c := range p.Components {
		v.C = append(v.C, comp{c.Name, c.MadeIn, c.Plant, c.Group, c.HTS})
	}
	for _, o := range p.Operations {
		v.O = append(v.O, op{o.Name, o.Plant, o.Group})
	}
	for _, pl := range p.Plants {
		k := append([]string(nil), pl.Capabilities...)
		sort.Strings(k)
		v.Pl = append(v.Pl, plant{pl.ID, pl.Name, pl.Country, k})
	}
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// StructuredFacts writes the facts the page itself generates from a product
// when no family template applies (frontend structuredFacts): the product line,
// its description, parts with country and plant, operations and plants, and
// nothing else. A request whose facts equal this text for its own product, with
// the draft's own description, carries no narrative of its own.
func StructuredFacts(p domain.Product) string {
	// A plant with no name of its own, or named only by its country, is its
	// country (#1283), as in the frontend.
	countryOnly := func(pl domain.Plant) bool {
		n := strings.TrimSpace(pl.Name)
		return pl.Country != "" && (n == "" || strings.EqualFold(n, strings.TrimSpace(pl.Country)))
	}
	label := func(pl domain.Plant) string {
		if countryOnly(pl) {
			return pl.Country
		}
		var parts []string
		for _, s := range []string{pl.Name, pl.Country} {
			if s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	}
	where := func(id, madeIn string) string {
		if id == "" {
			return ""
		}
		for _, pl := range p.Plants {
			if pl.ID == id {
				if countryOnly(pl) {
					if strings.EqualFold(strings.TrimSpace(madeIn), strings.TrimSpace(pl.Country)) {
						return ""
					}
					return " in " + pl.Country
				}
				if l := label(pl); l != "" {
					return " at " + l
				}
				return ""
			}
		}
		return ""
	}
	var b strings.Builder
	b.WriteString("Product: " + strings.TrimSpace(p.Name) + ".\n")
	if d := strings.TrimSpace(p.Description); d != "" {
		b.WriteString(d + "\n")
	}
	if len(p.Components) > 0 {
		b.WriteString("\nParts:\n")
		for _, c := range p.Components {
			b.WriteString("- " + c.Name)
			if c.MadeIn != "" {
				b.WriteString(": made in " + c.MadeIn)
			}
			b.WriteString(where(c.Plant, c.MadeIn) + "\n")
		}
	}
	if len(p.Operations) > 0 {
		b.WriteString("\nOperations:\n")
		for _, o := range p.Operations {
			b.WriteString("- " + o.Name + where(o.Plant, "") + "\n")
		}
	}
	if len(p.Plants) > 0 {
		b.WriteString("\nPlants:\n")
		for _, pl := range p.Plants {
			l := label(pl)
			if l == "" {
				l = pl.ID
			}
			b.WriteString("- " + l)
			if len(pl.Capabilities) > 0 {
				b.WriteString("; capabilities: " + strings.Join(pl.Capabilities, ", "))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// plantFor is the draft plant a "Unit cost in <country>" or "Unit cost at
// <plant>" column names, or "". A country names its one plant: with privacy
// on, plant names in the draft and in a header are masked differently, but
// countries are not (#1328).
func plantFor(plants []domain.Plant, pc bom.PlantCost) string {
	if pc.Country != "" {
		found := ""
		for _, p := range plants {
			if p.Country == pc.Country {
				if found != "" {
					return "" // two plants there: the column does not say which
				}
				found = p.ID
			}
		}
		return found
	}
	return plantNamed(plants, pc.Plant)
}

// plantNamed is the ID of the plant called name ("Johor" also finds
// "Johor plant"), or "".
func plantNamed(plants []domain.Plant, name string) string {
	want := bom.PlantIdentity(name)
	for _, alt := range []string{want, want + " plant"} {
		for _, p := range plants {
			if bom.PlantIdentity(p.Name) == alt {
				return p.ID
			}
		}
	}
	return ""
}
