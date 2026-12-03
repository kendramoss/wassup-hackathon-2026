package bom

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// PartFact is what one row of a labelled parts table states about a part,
// exactly as written: quantity, unit, unit cost, tariff code and its edition.
// Row is the row's original position in the sheet. A labelled column whose
// cell is empty is listed in Missing; a cell that is not a plain number or
// code is kept and listed in Unclear. Nothing is guessed and nothing is
// summed: the numbers stay the file's own words.
type PartFact struct {
	Row      int      `json:"row"`
	Name     string   `json:"name"`
	Qty      string   `json:"qty,omitempty"`
	Unit     string   `json:"unit,omitempty"`
	UnitCost string   `json:"unit_cost,omitempty"`
	HTS      string   `json:"hts,omitempty"`
	Edition  string   `json:"hts_edition,omitempty"`
	Missing  []string `json:"missing,omitempty"`
	Unclear  []string `json:"unclear,omitempty"`
	// CostAt is the part's unit cost at other plants, from "Unit cost at
	// <plant> (USD)" columns (#1328): only cells that are plain amounts.
	CostAt []PlantCost `json:"cost_at,omitempty"`
	// Operation is true for an operation row (final assembly): it is read for
	// its cost only.
	Operation bool `json:"operation,omitempty"`
}

// PlantCost is one part's unit cost at another plant: Country for a "Unit
// cost in <country>" column, else Plant as the header names it.
type PlantCost struct {
	Plant    string `json:"plant,omitempty"`
	Country  string `json:"country,omitempty"`
	UnitCost string `json:"unit_cost"`
}

// Facts is the deterministic reading of one labelled table: the product-level
// money the old importer read (ParseMoney), the part rows, the column labels
// as written, and the sheet's own product and family cells.
type Facts struct {
	Money   Money
	Parts   []PartFact
	Labels  map[string]string
	Product string
	Family  string
	// Warnings are ParseMoney's plus the table's own, value-free.
	Warnings []string
}

// MaxFactValueRunes cuts a cell kept as a fact. A longer cell is kept cut and
// listed as unclear.
const MaxFactValueRunes = 64

var factAliases = map[string][]string{
	"unit":    {"unit", "uom", "unit of measure", "qty unit", "quantity unit", "units of measure"},
	"edition": {"hts edition", "hts revision", "hts version", "code edition", "hs edition", "hs version", "tariff edition"},
}

var codeLike = regexp.MustCompile(`^[0-9]{4}(?:[. ]?[0-9]{2}){0,3}$`)

// FindHeader returns the index of the first row that is a parts-table header
// (a name column and a country column, as Parse requires), or -1. A title or
// a note above the table is skipped; nothing is read before the header.
func FindHeader(rows [][]string) int {
	for i, r := range rows {
		if blank(r) {
			continue
		}
		if _, err := columns(r); err == nil {
			return i
		}
	}
	return -1
}

// ReadFacts reads a table whose header is rows[0] (see FindHeader). nums gives
// the original sheet row number of each row, aligned to rows. It reuses
// ParseMoney for the product's HTS and import value, so a sheet gets exactly
// the money the older importer gave it, and adds the part rows.
func ReadFacts(rows [][]string, nums []int) Facts {
	f := Facts{Labels: map[string]string{}}
	if len(rows) < 2 {
		return f
	}
	f.Money, f.Warnings = ParseMoney(rows, Options{})
	f.Product, f.Family = SheetInfo(rows)
	col, err := columns(rows[0])
	if err != nil {
		return f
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
		for key, names := range factAliases {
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
	// A unit cost column that names a currency ("Unit cost (EUR)") is still the
	// unit cost column: its label is kept so the currency can be checked.
	if _, ok := col["unit_cost"]; !ok {
		for i, h := range rows[0] {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(h)), "unit cost") && !isPlantCostHeader(h) {
				col["unit_cost"] = i
				break
			}
		}
	}
	for key, i := range col {
		switch key {
		case "qty", "unit", "unit_cost", "hts", "edition", "annual_units", "unit_price":
			f.Labels[key] = clip(strings.TrimSpace(rows[0][i]))
		}
	}
	cell := func(row []string, key string) (string, bool) {
		i, ok := col[key]
		if !ok {
			return "", false
		}
		if i < len(row) {
			return strings.TrimSpace(row[i]), true
		}
		return "", true
	}
	plantCols := PlantCostColumns(rows[0])
	for n, row := range rows[1:] {
		if blank(row) || n+1 >= len(nums) {
			continue
		}
		kind, _ := cell(row, "type")
		operation := strings.EqualFold(kind, "operation")
		if kind != "" && !strings.EqualFold(kind, "component") && !operation {
			continue
		}
		name, _ := cell(row, "name")
		if name == "" {
			continue
		}
		p := PartFact{Row: nums[n+1], Name: clipKeep(name), Operation: operation}
		read := func(key string, dst *string, check func(string) bool) {
			v, has := cell(row, key)
			if !has {
				return
			}
			if v == "" {
				p.Missing = append(p.Missing, key)
				return
			}
			*dst = clip(v)
			if utf8.RuneCountInString(v) > MaxFactValueRunes || (check != nil && !check(v)) {
				p.Unclear = append(p.Unclear, key)
			}
		}
		read("qty", &p.Qty, isAmount)
		read("unit", &p.Unit, nil)
		read("unit_cost", &p.UnitCost, isAmount)
		read("hts", &p.HTS, func(v string) bool { return codeLike.MatchString(v) })
		read("edition", &p.Edition, nil)
		for _, col := range plantCols {
			if col.Index < len(row) {
				if v := strings.TrimSpace(row[col.Index]); v != "" && isAmount(v) && utf8.RuneCountInString(v) <= MaxFactValueRunes {
					c := PlantCost{Country: col.Country, UnitCost: v}
					if c.Country == "" {
						c.Plant = clip(col.Plant)
					}
					p.CostAt = append(p.CostAt, c)
				}
			}
		}
		f.Parts = append(f.Parts, p)
	}
	return f
}

func isAmount(v string) bool { _, ok := amount(v); return ok }

func clip(s string) string {
	if utf8.RuneCountInString(s) <= MaxFactValueRunes {
		return s
	}
	return string([]rune(s)[:MaxFactValueRunes])
}

func clipKeep(s string) string { return clip(s) }

// ClipFact cuts s as a fact's name is cut, so a draft name can be matched
// with the fact read from the same row.
func ClipFact(s string) string { return clip(s) }
