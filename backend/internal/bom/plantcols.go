package bom

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// One file for parts and money (#1328). Beside the row's own "Unit cost
// (USD)", a parts list may carry one unit-cost column per plant,
//
//	Unit cost at Johor plant (USD)
//
// (the cost of the row's part or operation if made at that plant), and
// product-level duty rates by origin,
//
//	Duty rate Malaysia (%)
//
// read from the first non-empty cell, like Annual units.

var (
	// "Unit cost at <plant>", with the currency in brackets.
	reUnitCostAt = regexp.MustCompile(`(?i)^unit cost at\s+(.+?)\s*(?:\(([^()]*)\))?$`)
	reDutyRate   = regexp.MustCompile(`(?i)^duty rate\s+(?:for\s+|in\s+)?([^()%]+?)\s*(?:\(\s*%\s*\)|%)?$`)
	reUSD        = regexp.MustCompile(`(?i)^(usd|us\$|\$|us dollars?)$`)
)

// PlantCostColumn is a "Unit cost at <plant> (USD)" column.
type PlantCostColumn struct {
	Index int
	Plant string // the plant name as written in the header
	ID    string // the plant's ID in the parsed product; "" when the sheet has no such plant
}

// DutyRateColumn is a "Duty rate <country> (%)" column.
type DutyRateColumn struct {
	Index   int
	Country string // canonical
}

// IsPlantCostHeader reports whether a header is a per-plant unit cost column,
// so it is never read as the row's own "Unit cost".
func IsPlantCostHeader(h string) bool {
	return reUnitCostAt.MatchString(strings.TrimSpace(h))
}

// ExtraColumns reads the per-plant unit cost and duty rate columns of a header.
// ids are the product's plant IDs (NewPlantIDs of the same rows). A column
// that cannot be used is left out with a warning that says how to fix it.
func ExtraColumns(header []string, ids PlantIDs) ([]PlantCostColumn, []DutyRateColumn, []string) {
	var plants []PlantCostColumn
	var duties []DutyRateColumn
	var warnings []string
	seenPlant, seenCountry := map[string]bool{}, map[string]bool{}
	for i, raw := range header {
		h := strings.TrimSpace(raw)
		if m := reUnitCostAt.FindStringSubmatch(h); m != nil {
			plant, cur := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
			if !reUSD.MatchString(cur) {
				warnings = append(warnings, fmt.Sprintf("column %q: unit costs are read in US dollars only; name the column %q", h, "Unit cost at "+plant+" (USD)"))
				continue
			}
			id, ok := ids.byIdentity[PlantIdentity(plant)]
			if !ok {
				warnings = append(warnings, fmt.Sprintf("column %q: %s is not a plant in this parts list; add a row of type plant for it (name, country and plant capabilities), or its costs are ignored", h, plant))
				continue
			}
			if seenPlant[id] {
				warnings = append(warnings, fmt.Sprintf("column %q: a second unit cost column for %s; ignored", h, plant))
				continue
			}
			seenPlant[id] = true
			plants = append(plants, PlantCostColumn{Index: i, Plant: plant, ID: id})
			continue
		}
		if m := reDutyRate.FindStringSubmatch(h); m != nil {
			c, ok := domain.KnownCountry(strings.TrimSpace(m[1]))
			if !ok {
				warnings = append(warnings, fmt.Sprintf("column %q: %q is not a country; name the column like \"Duty rate China (%%)\"", h, strings.TrimSpace(m[1])))
				continue
			}
			if seenCountry[c] {
				continue
			}
			seenCountry[c] = true
			duties = append(duties, DutyRateColumn{Index: i, Country: c})
		}
	}
	return plants, duties, warnings
}

// dutyRate reads a duty rate cell, a percent from 0 to 100 with or without
// "%", as the fraction Economics.DutyRates holds (16.4 -> 0.164).
func dutyRate(v string) (float64, bool) {
	f, ok := amount(strings.TrimSuffix(strings.TrimSpace(v), "%"))
	if !ok || f > 100 {
		return 0, false
	}
	return math.Round(f*1e7) / 1e9, true
}
