package extract

import (
	"bytes"
	"context"
	"fmt"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/bom"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/duty"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
)

// MaxFactParts bounds the part facts kept from all spreadsheets together.
const MaxFactParts = 300

// SheetRead says what was read from one visible sheet: Recognised is false when
// no row is a parts-table header (a name column and a country column), so no
// quantity, unit, value or code was read from it.
type SheetRead struct {
	File       int  `json:"file"`
	Sheet      int  `json:"sheet"`
	Recognised bool `json:"recognised"`
}

// SheetPart is a bom.PartFact with where it came from.
type SheetPart struct {
	File  int `json:"file"`
	Sheet int `json:"sheet"`
	bom.PartFact
	// Costed is true when the part's cost went into a group cost.
	Costed bool `json:"costed,omitempty"`
	// CostGroup and CostCountry are the bucket the cost went to (the draft's
	// group, and the country of its plant), so a wrong grouping can be seen.
	CostGroup   string `json:"cost_group,omitempty"`
	CostCountry string `json:"cost_country,omitempty"`
}

// SheetFacts are the deterministic facts of the uploaded spreadsheets: the
// labelled part columns (never inferred from unlabelled numbers), the
// product-level HTS and money the older importer read, and the sheet's own
// product and family cells. It is stored in the sealed source, so it is
// minimized with the rest of it, and carried to the draft.
type SheetFacts struct {
	Sheets      []SheetRead       `json:"sheets"`
	Parts       []SheetPart       `json:"parts,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	HTS         string            `json:"hts,omitempty"`
	AnnualUnits float64           `json:"annual_units,omitempty"`
	UnitPrice   float64           `json:"unit_price_usd,omitempty"`
	Annual      float64           `json:"annual_import_value_usd,omitempty"`
	// DutyRates are the file's own duty rates by origin (0.164 = 16.4%, #1328).
	DutyRates map[string]float64 `json:"duty_rates,omitempty"`
	Product   string             `json:"product,omitempty"`
	Family    string             `json:"family,omitempty"`
	Warnings  []string           `json:"warnings,omitempty"`
	Truncated bool               `json:"truncated,omitempty"`
	// CostUnclear lists the parts whose unit cost is not in a group cost.
	CostUnclear []CostUnclear `json:"cost_unclear,omitempty"`
	// Tables are the typed rows of the sheets and pages, built by the server
	// from the uploaded bytes and stored projected. They are the only source
	// of the model-facing document text once present, and they are never part
	// of a draft or a response.
	Tables []TableFact `json:"tables,omitempty"`
}

// TableCaution says, from the stored tables, whether some columns could not be
// read as separate columns, so the draft can warn.
func (sf *SheetFacts) tableCaution() bool {
	if sf == nil {
		return false
	}
	for _, t := range sf.Tables {
		if len(t.Reason) > 0 {
			return true
		}
	}
	return false
}

// ReadSheetFacts reads the spreadsheets among files, or returns nil when there
// are none. Read errors were already reported by PrepareMedia; here a file that
// cannot be read again simply contributes nothing.
func ReadSheetFacts(ctx context.Context, files []File) *SheetFacts {
	var out *SheetFacts
	for fi, f := range files {
		if !isSheet(f.Info) {
			continue
		}
		if out == nil {
			out = &SheetFacts{Sheets: []SheetRead{}, Labels: map[string]string{}}
		}
		sheets, err := bom.ReadSheets(ctx, bytes.NewReader(f.Data))
		if err != nil {
			continue
		}
		for si, s := range sheets {
			h := bom.FindHeader(s.Rows)
			out.Sheets = append(out.Sheets, SheetRead{File: fi + 1, Sheet: si + 1, Recognised: h >= 0})
			if h < 0 {
				continue
			}
			facts := bom.ReadFacts(s.Rows[h:], s.RowNumbers[h:])
			for k, v := range facts.Labels {
				if _, ok := out.Labels[k]; !ok {
					out.Labels[k] = v
				}
			}
			for _, p := range facts.Parts {
				if len(out.Parts) >= MaxFactParts {
					out.Truncated = true
					break
				}
				out.Parts = append(out.Parts, SheetPart{File: fi + 1, Sheet: si + 1, PartFact: p})
			}
			if out.HTS == "" {
				out.HTS = facts.Money.HTS
			}
			if out.AnnualUnits == 0 {
				out.AnnualUnits = facts.Money.AnnualUnits
			}
			if out.UnitPrice == 0 {
				out.UnitPrice = facts.Money.UnitPriceUSD
			}
			if out.Annual == 0 {
				out.Annual = facts.Money.AnnualImportValueUSD
			}
			for c, r := range facts.Money.DutyRates {
				if _, ok := out.DutyRates[c]; !ok {
					if out.DutyRates == nil {
						out.DutyRates = map[string]float64{}
					}
					out.DutyRates[c] = r
				}
			}
			if out.Product == "" {
				out.Product = facts.Product
			}
			if out.Family == "" {
				out.Family = facts.Family
			}
			out.Warnings = append(out.Warnings, facts.Warnings...)
		}
	}
	return out
}

// Apply puts the sheet facts on a draft: the product HTS and the economics
// with their file provenance, the part facts, and the warnings that say what
// could not be read. It adds only what the file states.
func (sf *SheetFacts) Apply(d *Draft) {
	if sf == nil {
		return
	}
	d.Warnings = append(d.Warnings, sf.Warnings...)
	if sf.tableCaution() {
		d.Warnings = append(d.Warnings, "Some table columns in the document could not be read as separate columns; check the countries, processes and quantities that were taken from it.")
	}
	defer func() {
		cp := *sf
		cp.Tables = nil
		d.SheetFacts = &cp
	}()
	sources := map[string]string{}
	if sf.HTS != "" {
		if code, ok := duty.LiveHTS(sf.HTS); ok {
			d.Product.HTS = code
			sources["hts"] = "file"
		} else {
			d.Warnings = append(d.Warnings, "hts in the file is not a valid 8- or 10-digit HTS number; ignored")
		}
	}
	if sf.Annual > 0 {
		d.Economics = &planner.Economics{Illustrative: true, AnnualImportValueUSD: sf.Annual}
		sources["annual_import_value_usd"] = "file"
	}
	sf.Join(d)
	if len(sf.DutyRates) > 0 {
		if d.Economics == nil {
			d.Economics = &planner.Economics{Illustrative: true}
		}
		if d.Economics.DutyRates == nil {
			d.Economics.DutyRates = map[string]float64{}
		}
		for c, r := range sf.DutyRates {
			if _, given := d.Economics.DutyRates[c]; !given {
				d.Economics.DutyRates[c] = r
			}
		}
		sources["duty_rates"] = "file"
	}
	if d.EconomicsSources["group_costs"] == "file" && (d.FamilySource == "default" || d.FamilySource == "ai") {
		// A guessed family (#1159) groups the costs as a default one does:
		// not the user's choice, so the grouping is flagged the same way.
		d.EconomicsSources["group_costs"] = "file_default_grouping"
		which := "the default product family's groups"
		if d.FamilySource == "ai" {
			which = "the groups of the product family UndeLabs guessed"
		}
		d.Warnings = append(d.Warnings, "Group costs were put into "+which+", which you did not choose. Check each group, or pick a product family and upload again.")
	}
	for k, v := range sources {
		if d.EconomicsSources == nil {
			d.EconomicsSources = map[string]string{}
		}
		d.EconomicsSources[k] = v
	}
	recognised := 0
	for _, s := range sf.Sheets {
		if s.Recognised {
			recognised++
		}
	}
	if len(sf.Sheets) > 0 && recognised == 0 {
		d.Warnings = append(d.Warnings, "No quantities, units, values or tariff codes were read from the spreadsheet: no header row names a part and a country column. Add them in the parts table or money inputs if they matter.")
	}
	if sf.Truncated {
		d.Warnings = append(d.Warnings, fmt.Sprintf("Only the first %d spreadsheet rows were kept as part facts.", MaxFactParts))
	}
	if len(sf.CostUnclear) > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("%d part row(s) with a unit cost are not in the group costs (see the reason for each); add them under money inputs.", len(sf.CostUnclear)))
	}
}
