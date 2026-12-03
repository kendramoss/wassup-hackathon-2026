package bom

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// Money is what a BOM's optional money columns say (all optional):
//
//	unit_cost_usd    cost of one of this row's parts (or of the operation) per finished unit
//	qty              parts per finished unit (default 1)
//	annual_units     finished units imported a year (the first non-empty cell)
//	unit_price_usd   import price of one finished unit (the first non-empty cell)
//	hts              the product's HTS subheading (the first non-empty cell)
//
//	unit cost at <plant> (USD)   the same part's cost at another plant (#1328)
//	duty rate <country> (%)       the duty rate for that origin (the first non-empty cell)
//
// A group's yearly cost at a plant is the sum of its rows' unit cost × qty ×
// annual units; the yearly import value is annual units × unit price. With
// "unit cost at" columns one file holds both plants' costs, so the money
// inputs start filled for every plant it names.
type Money struct {
	HTS                  string                        `json:"hts,omitempty"`
	AnnualUnits          float64                       `json:"annual_units,omitempty"`
	UnitPriceUSD         float64                       `json:"unit_price_usd,omitempty"`
	AnnualImportValueUSD float64                       `json:"annual_import_value_usd,omitempty"`
	GroupCosts           map[string]map[string]float64 `json:"group_costs,omitempty"`
	// DutyRates is the duty rate by origin country the file states, as a
	// fraction (16.4% is 0.164), keyed by canonical country name.
	DutyRates map[string]float64 `json:"duty_rates,omitempty"`
}

// PlantCostColumn is a "Unit cost at <plant> (USD)" or "Unit cost in
// <country> (USD)" column: Country when the header names a country (its one
// plant), else Plant as written.
type PlantCostColumn struct {
	Index   int
	Plant   string
	Country string
}

// DutyColumn is a "Duty rate <country> (%)" column; Country is canonical.
type DutyColumn struct {
	Index   int
	Country string
}

var (
	plantCostHeader = regexp.MustCompile(`(?i)^unit cost (?:at|in)\s+(.+?)\s*(?:\(usd\)|usd)?$`)
	dutyHeader      = regexp.MustCompile(`(?i)^duty rate\s+(?:for\s+|in\s+)?(.+?)\s*(?:\(%\)|%)?$`)
)

// PlantCostColumns returns the header's "Unit cost at <plant>" and "Unit
// cost in <country>" columns.
func PlantCostColumns(header []string) []PlantCostColumn {
	var out []PlantCostColumn
	for i, h := range header {
		if m := plantCostHeader.FindStringSubmatch(strings.TrimSpace(h)); m != nil && strings.TrimSpace(m[1]) != "" {
			name := strings.TrimSpace(m[1])
			country, ok := domain.KnownCountry(name) // "Johor" is a plant, not a country
			if !ok {
				country = ""
			}
			out = append(out, PlantCostColumn{Index: i, Plant: name, Country: country})
		}
	}
	return out
}

// DutyColumns returns the header's "Duty rate <country> (%)" columns whose
// country is recognised.
func DutyColumns(header []string) []DutyColumn {
	var out []DutyColumn
	for i, h := range header {
		if m := dutyHeader.FindStringSubmatch(strings.TrimSpace(h)); m != nil {
			if c, ok := domain.KnownCountry(m[1]); ok {
				out = append(out, DutyColumn{Index: i, Country: c})
			}
		}
	}
	return out
}

// isPlantCostHeader reports whether h is a "Unit cost at <plant>" header,
// which is never the row's own unit cost column.
func isPlantCostHeader(h string) bool { return plantCostHeader.MatchString(strings.TrimSpace(h)) }

// LookupPlant is the plant ID for a plant name written in a column header:
// the name as written, or with " plant" added ("Johor" for "Johor plant").
func (p PlantIDs) LookupPlant(name string) (string, bool) {
	if id, ok := p.lookup(name, ""); ok {
		return id, true
	}
	return p.lookup(name+" plant", "")
}

var moneyAliases = map[string][]string{
	"unit_cost":    {"unit_cost_usd", "unit cost usd", "unit cost (usd)", "unit cost", "unit_cost", "cost per unit", "cost (usd)", "cost"},
	"qty":          {"qty", "quantity", "qty per unit", "quantity per unit"},
	"annual_units": {"annual_units", "annual units", "units per year", "units a year", "annual volume", "yearly units"},
	"unit_price":   {"unit_price_usd", "unit price usd", "unit price (usd)", "unit price", "unit_price", "import price", "fob price"},
	"hts":          {"hts", "hts code", "hts_code", "hts number", "hs code", "tariff code"},
}

// ParseMoney reads the money columns of rows (header first) for the product
// Parse built from the same rows. A sheet without them gives an empty Money
// and no warnings.
func ParseMoney(rows [][]string, opts Options) (Money, []string) {
	var m Money
	for len(rows) > 0 && blank(rows[0]) {
		rows = rows[1:]
	}
	if len(rows) < 2 {
		return m, nil
	}
	col, err := columns(rows[0])
	if err != nil {
		return m, nil
	}
	for i, h := range rows[0] {
		h = strings.ToLower(strings.TrimSpace(h))
		for key, names := range moneyAliases {
			if _, done := col[key]; done {
				continue
			}
			for _, n := range names {
				if h == n {
					col[key] = i
				}
			}
		}
	}
	cell := func(row []string, key string) string {
		if i, ok := col[key]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	// The plant IDs are Parse's: built once from the same rows, so a cost is
	// keyed by the ID of the component's plant in the parsed product.
	ids := NewPlantIDs(rows)
	plantCols, dutyCols := PlantCostColumns(rows[0]), DutyColumns(rows[0])
	var warnings []string
	// colPlant is each plant column's plant ID: by country, the one plant
	// there; else by name.
	colPlant := map[int]string{}
	byCountry := map[string]map[string]bool{}
	for _, row := range rows[1:] {
		name, country := "", ""
		if i, ok := col["name"]; ok && i < len(row) {
			name = strings.TrimSpace(row[i])
		}
		if i, ok := col["country"]; ok && i < len(row) {
			country = domain.NormalizeCountry(row[i])
		}
		if name == "" || country == "" {
			continue
		}
		plant, kind := "", ""
		if i, ok := col["plant"]; ok && i < len(row) {
			plant = strings.TrimSpace(row[i])
		}
		if i, ok := col["type"]; ok && i < len(row) {
			kind = strings.ToLower(strings.TrimSpace(row[i]))
		}
		if byCountry[country] == nil {
			byCountry[country] = map[string]bool{}
		}
		byCountry[country][ids.ID(rowPlantName(kind, name, plant, country), country)] = true
	}
	for _, pc := range plantCols {
		header := clip(rows[0][pc.Index])
		if pc.Country != "" {
			switch len(byCountry[pc.Country]) {
			case 1:
				for id := range byCountry[pc.Country] {
					colPlant[pc.Index] = id
				}
			case 0:
				warnings = append(warnings, fmt.Sprintf("column %q names a country with no plant in the file; its costs are ignored", header))
			default:
				warnings = append(warnings, fmt.Sprintf("column %q names a country with more than one plant; name the plant instead (Unit cost at <plant>); its costs are ignored", header))
			}
			continue
		}
		if id, ok := ids.LookupPlant(pc.Plant); ok {
			colPlant[pc.Index] = id
		} else {
			warnings = append(warnings, fmt.Sprintf("column %q names a plant that is not in the file; its costs are ignored", header))
		}
	}
	type cost struct {
		group, plant string
		perUnit      float64
	}
	var costs []cost
	for n, row := range rows[1:] {
		line := n + 2
		if blank(row) {
			continue
		}
		if v := cell(row, "hts"); v != "" && m.HTS == "" {
			m.HTS = v
		}
		if v := cell(row, "annual_units"); v != "" && m.AnnualUnits == 0 {
			if f, ok := amount(v); ok {
				m.AnnualUnits = f
			} else {
				warnings = append(warnings, fmt.Sprintf("row %d: annual units %q is not a number; ignored", line, v))
			}
		}
		if v := cell(row, "unit_price"); v != "" && m.UnitPriceUSD == 0 {
			if f, ok := amount(v); ok {
				m.UnitPriceUSD = f
			} else {
				warnings = append(warnings, fmt.Sprintf("row %d: unit price %q is not a number; ignored", line, v))
			}
		}
		for _, dc := range dutyCols {
			v := ""
			if dc.Index < len(row) {
				v = strings.TrimSpace(row[dc.Index])
			}
			if v == "" || m.DutyRates[dc.Country] != 0 {
				continue
			}
			f, ok := amount(strings.TrimSuffix(v, "%"))
			if !ok || f > 100 {
				warnings = append(warnings, fmt.Sprintf("row %d: duty rate %q for %s is not a percentage from 0 to 100; ignored", line, clip(v), dc.Country))
				continue
			}
			if m.DutyRates == nil {
				m.DutyRates = map[string]float64{}
			}
			m.DutyRates[dc.Country] = math.Round(f*1e6) / 1e8 // 16.4% is 0.164, not 0.16399999999999998
		}
		// Parse rejects a row without a name or country (and fails the import),
		// so it creates no cost here.
		if cell(row, "name") == "" || domain.NormalizeCountry(cell(row, "country")) == "" {
			continue
		}
		if strings.ToLower(cell(row, "type")) == "plant" {
			continue
		}
		g, ok := matchGroup(cell(row, "group"), opts.Template)
		if !ok || g == "" {
			continue // Parse already warned about the group
		}
		qty := 1.0
		if q := cell(row, "qty"); q != "" {
			if qf, ok := amount(q); ok {
				qty = qf
			}
		}
		// add records one cost of this row's part at plant.
		add := func(v, plant, what string) {
			f, ok := amount(v)
			if !ok {
				warnings = append(warnings, fmt.Sprintf("row %d: %s %q is not a number; ignored", line, what, clip(v)))
				return
			}
			perUnit := f * qty
			if !finite(perUnit) {
				warnings = append(warnings, fmt.Sprintf("row %d: %s times qty is too large; ignored", line, what))
				return
			}
			costs = append(costs, cost{group: g, plant: plant, perUnit: perUnit})
		}
		if v := cell(row, "unit_cost"); v != "" {
			if plant, ok := ids.lookup(cell(row, "plant"), cell(row, "country")); ok {
				add(v, plant, "unit cost")
			} else {
				warnings = append(warnings, fmt.Sprintf("row %d: plant is not in the product; cost ignored", line))
			}
		}
		// The same part's cost at the other plants the file names (#1328). A
		// column for the row's own plant does not add to its unit cost.
		own, _ := ids.lookup(cell(row, "plant"), cell(row, "country"))
		for _, pc := range plantCols {
			plant, ok := colPlant[pc.Index]
			if !ok || pc.Index >= len(row) || strings.TrimSpace(row[pc.Index]) == "" {
				continue
			}
			if plant == own && cell(row, "unit_cost") != "" {
				continue
			}
			add(strings.TrimSpace(row[pc.Index]), plant, "unit cost at "+pc.Plant)
		}
	}
	if m.AnnualUnits > 0 && m.UnitPriceUSD > 0 {
		v := m.AnnualUnits * m.UnitPriceUSD
		if finite(v) {
			m.AnnualImportValueUSD = v
		} else {
			warnings = append(warnings, "annual import value is too large; ignored")
		}
	}
	if len(costs) > 0 {
		if m.AnnualUnits == 0 {
			warnings = append(warnings, "unit costs need annual_units to become yearly group costs; add an annual_units value")
		} else {
			m.GroupCosts = map[string]map[string]float64{}
			for _, c := range costs {
				if m.GroupCosts[c.group] == nil {
					m.GroupCosts[c.group] = map[string]float64{}
				}
				next := c.perUnit * m.AnnualUnits
				sum := m.GroupCosts[c.group][c.plant] + next
				if !finite(next) || !finite(sum) {
					warnings = append(warnings, fmt.Sprintf("group cost for %s at %s is too large; ignored", c.group, c.plant))
					continue
				}
				m.GroupCosts[c.group][c.plant] = sum
			}
		}
	}
	return m, warnings
}

// finite reports whether a parsed or derived money value can be serialized as
// JSON. encoding/json refuses NaN and Inf; leaving one in the result would
// turn an import into an empty HTTP 200.
func finite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

// SheetInfo reads the optional product-level columns: the product name
// (product / product name) and its family (family / product family), each
// from the first non-empty cell (18 Oct).
func SheetInfo(rows [][]string) (productName, family string) {
	for len(rows) > 0 && blank(rows[0]) {
		rows = rows[1:]
	}
	if len(rows) < 2 {
		return "", ""
	}
	pi, fi := -1, -1
	for i, h := range rows[0] {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "product", "product name", "product_name":
			if pi < 0 {
				pi = i
			}
		case "family", "product family", "product_family":
			if fi < 0 {
				fi = i
			}
		}
	}
	for _, row := range rows[1:] {
		if pi >= 0 && pi < len(row) && productName == "" {
			productName = strings.TrimSpace(row[pi])
		}
		if fi >= 0 && fi < len(row) && family == "" {
			family = strings.TrimSpace(row[fi])
		}
	}
	return productName, family
}

// amount reads a non-negative finite number, allowing "$", "," and spaces.
// ParseFloat accepts Inf with no error, which a plain f >= 0 check lets through.
func amount(s string) (float64, bool) {
	s = strings.NewReplacer("$", "", ",", "", " ", "", "USD", "", "usd", "").Replace(s)
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil && f >= 0 && finite(f)
}

// lookup is ID for a plant the sheet declares: ok is false for a name that no
// accepted row contributed, whose fallback slug could equal another plant's ID.
func (p PlantIDs) lookup(plant, country string) (string, bool) {
	name := rowPlantName("", "", strings.TrimSpace(plant), country)
	id, ok := p.byIdentity[PlantIdentity(name)]
	return id, ok
}

// Amount is amount for other packages: a non-negative finite number written
// with optional "$", "," and spaces, or false.
func Amount(s string) (float64, bool) { return amount(s) }
