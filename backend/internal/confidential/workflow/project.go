package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
)

// CompileValue projects an entire workflow snapshot together: case, history and
// new inputs share one vocabulary. It operates on JSON data, never llm.Request
// (whose non-JSON Parts must be handled by the raw-send guard).
func CompileValue(ctx context.Context, rt *enforce.Runtime, p confidential.Principal, scope confidential.Scope, groups []string, input any, purposes ...confidential.Purpose) (confidential.Compiled, any, error) {
	purpose := confidential.PurposeCustomerWorkflow
	if len(purposes) == 1 {
		purpose = purposes[0]
	} else if len(purposes) > 1 {
		return confidential.Compiled{}, nil, confidential.ErrDenied
	}
	var out any
	c, err := rt.Service().Compile(ctx, p, scope, purpose, func(pr *confidential.Projector) error {
		pr.AllowFunctionalIDs(groups...)
		if TextTaintFrom(ctx) {
			pr.TaintTables()
		}
		if err := rt.Service().RebaseCase(ctx, p, scope, pr); err != nil {
			return err
		}
		var err error
		for pass := 0; pass < 4; pass++ {
			before := pr.Known()
			pr.SeedKnown()
			out, err = projectValue(pr, "", input)
			if err != nil {
				return err
			}
			if pr.Known() == before {
				return nil
			}
		}
		return confidential.ErrAmbiguousEntity
	})
	return c, out, err
}

// PrepareValue extends only the already-bound operation's vocabulary. It is
// used for locally parsed multipart content before a workflow sees its text.
func PrepareValue(ctx context.Context, rt *enforce.Runtime, groups []string, input any) (any, error) {
	op, ok := enforce.OperationFrom(ctx)
	if !ok {
		return nil, confidential.ErrDenied
	}
	var out any
	_, err := rt.Service().Prepare(ctx, op.Principal(), op.Scope(), op.Purpose(), func(pr *confidential.Projector) error {
		pr.AllowFunctionalIDs(groups...)
		if TextTaintFrom(ctx) {
			pr.TaintTables()
		}
		if err := rt.Service().RebaseCase(ctx, op.Principal(), op.Scope(), pr); err != nil {
			return err
		}
		var err error
		for pass := 0; pass < 4; pass++ {
			before := pr.Known()
			pr.SeedKnown()
			out, err = projectValue(pr, "", input)
			if err != nil {
				return err
			}
			if pr.Known() == before {
				return nil
			}
		}
		return confidential.ErrAmbiguousEntity
	})
	return out, err
}
func JSONValue(v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, confidential.ErrAmbiguousEntity
	}
	var out any
	if err = json.Unmarshal(b, &out); err != nil {
		return nil, confidential.ErrAmbiguousEntity
	}
	return out, nil
}
func projectValue(p *confidential.Projector, key string, v any) (any, error) {
	switch x := v.(type) {
	case nil, bool, float64:
		return x, nil
	case string:
		if key == "url" {
			prefix := "https://rulings.cbp.gov/ruling/"
			if strings.HasPrefix(x, prefix) && domain.ValidRulingID(strings.TrimPrefix(x, prefix)) {
				return x, nil
			}
		}
		if x != "" {
			switch key {
			case "company", "company_name", "manufacturer", "manufacturer_name", "supplier", "supplier_name", "vendor", "vendor_name", "customer", "customer_name", "buyer", "buyer_name", "seller", "seller_name", "consignee", "consignee_name", "shipper", "shipper_name", "importer", "importer_name", "exporter", "exporter_name":
				return p.Token(confidential.ClassCompany, x)
			case "contact", "contact_name", "signatory", "representative", "person_name", "full_name":
				return p.Token(confidential.ClassPerson, x)
			case "address", "postal_address", "street_address":
				return p.Token(confidential.ClassAddress, x)
			}
		}
		switch key {
		case "created_at", "updated_at", "at", "exported_at":
			if _, err := time.Parse(time.RFC3339Nano, x); err == nil {
				return x, nil
			}
		case "date":
			if _, err := time.Parse(time.DateOnly, x); err == nil {
				return x, nil
			}
		}
		f := confidential.FieldFree
		switch key {
		case "country", "made_in", "origin", "target":
			f = confidential.FieldCountry
		case "hts", "hts_code", "hs":
			f = confidential.FieldHTS
		case "agreement":
			f = confidential.FieldTradeAgreement
		case "edition":
			f = confidential.FieldEdition
		case "group":
			f = confidential.FieldFunctionalID
		}
		if (key == "plant" || key == "plant_id" || key == "to_plant" || key == "from_plant") && x != "" {
			return p.Token(confidential.ClassPlantID, x)
		}
		return p.Text(f, x)
	case []any:
		out := make([]any, len(x))
		childKey := key
		if key == "plants" {
			childKey = "plant_detail"
		}
		for i, a := range x {
			q, e := projectValue(p, childKey, a)
			if e != nil {
				return nil, e
			}
			out[i] = q
		}
		return out, nil
	case map[string]any:
		switch key {
		case "group_costs":
			return projectKeys(p, x, confidential.FieldFunctionalID, "", "plant_cost_map")
		case "groups", "still_from_china_as", "group_names":
			return projectKeys(p, x, confidential.FieldFunctionalID, "", "")
		case "plants", "plant_cost_map":
			return projectKeys(p, x, confidential.FieldFree, confidential.ClassPlantID, "")
		case "duty_rates", "duty_additional":
			return projectKeys(p, x, confidential.FieldCountry, "", "")
		}
		if key == "product" || (x["product"] == nil && x["name"] != nil && x["plants"] != nil && x["components"] != nil) {
			b, _ := json.Marshal(x)
			var product domain.Product
			decoder := json.NewDecoder(bytes.NewReader(b))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&product); err != nil {
				return nil, confidential.ErrAmbiguousEntity
			}
			clean, err := p.Product(product)
			if err != nil {
				return nil, err
			}
			return JSONValue(clean)
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(x))
		typed := hasTables(x)
		for _, k := range keys {
			if typed && k == "facts" {
				continue // regenerated from the projected tables below; the flattened text is never projected
			}
			if key == "plant_detail" && (k == "id" || k == "name") {
				if value, ok := x[k].(string); ok && value != "" {
					class := confidential.ClassPlantID
					if k == "name" {
						class = confidential.ClassPlantName
					}
					q, e := p.Token(class, value)
					if e != nil {
						return nil, e
					}
					out[k] = q
					continue
				}
			}
			projected, err := p.Text(confidential.FieldFree, k)
			if err != nil {
				return nil, err
			}
			if projected != k {
				return nil, confidential.ErrAmbiguousEntity
			}
			var q any
			var e error
			if key == "sheet_facts" && k == "tables" {
				q, e = projectTables(p, x[k])
			} else {
				q, e = projectValue(p, k, x[k])
			}
			if e != nil {
				return nil, e
			}
			out[k] = q
		}
		if err := regenerateFacts(x, out); err != nil {
			return nil, err
		}
		return out, nil
	default:
		return nil, confidential.ErrAmbiguousEntity
	}
}

// regenerateFacts replaces the facts of a source that carries projected typed
// tables by the text those tables render. A value without tables is untouched.
func hasTables(x map[string]any) bool {
	if _, ok := x["facts"].(string); !ok {
		return false
	}
	sf, ok := x["sheet_facts"].(map[string]any)
	if !ok {
		return false
	}
	tables, ok := sf["tables"].([]any)
	return ok && len(tables) > 0
}

func regenerateFacts(x, out map[string]any) error {
	if !hasTables(x) {
		return nil
	}
	sf, _ := out["sheet_facts"].(map[string]any)
	notes := out["unreadable"]
	if notes == nil {
		notes = out["source_unreadable"]
	}
	facts, err := factsFromTables(sf["tables"], notes)
	if err != nil {
		return err
	}
	out["facts"] = facts
	return nil
}

type textTaintKey struct{}

// WithTextTaint marks ctx: the values a compile or prepare under it projects
// are text of unknown origin (OCR of an upload, a JSON facts string), so table
// regions with a party word are tainted.
func WithTextTaint(ctx context.Context) context.Context {
	return context.WithValue(ctx, textTaintKey{}, true)
}

// TextTaintFrom reports whether ctx was marked by WithTextTaint.
func TextTaintFrom(ctx context.Context) bool {
	v, _ := ctx.Value(textTaintKey{}).(bool)
	return v
}

// CarriesTypedText reports whether a value holds typed tables: a "sheet_facts"
// object with tables, at any depth. Such text was projected cell by cell from
// authenticated parsed bytes and is not tainted.
func CarriesTypedText(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		if sf, ok := x["sheet_facts"].(map[string]any); ok {
			if t, ok := sf["tables"].([]any); ok && len(t) > 0 {
				return true
			}
		}
		for _, c := range x {
			if CarriesTypedText(c) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if CarriesTypedText(c) {
				return true
			}
		}
	}
	return false
}
