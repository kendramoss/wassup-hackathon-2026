package httpapi

import (
	"strconv"
	"strings"
	"testing"
)

// The party-header matrix on the three legacy routes (extract-media,
// /v1/products/extract, a JSON facts source) with a recording provider: every
// header variant at several table positions never sends a supplier name, and a
// table whose party words are only in part names keeps its parts, processes and
// countries.

var matrixHeaderVariants = []string{
	"Supplier & Contact Country", "Contact Person Country", "Supplier&Contact Country", "Supplier + Contact Country",
	"Supplier, Contact & Country", "Supplier (Contact) Country", "SUPPLIER   &  CONTACT  COUNTRY", "Supplier & Contact Country *",
	"Supplier & Contact Country Code", "Supplier Address", "Vendor Details", "Manufacturer Info", "Vendor (Tier 1)",
	"Ｓｕｐｐｌｉｅｒ & Ｃｏｎｔａｃｔ Ｃｏｕｎｔｒｙ",
	"Ｖｅｎｄｏｒ Details",
	"Supp​lier & Contact Country", "Supplier Address", "Vendor⁠ Details", "Supp­lier Details",
	"Suppliers Details", "Subsupplier Details", "Sub-Supplier Details", "Tier 2 Suppliers", "Vendors", "Supplier_Details",
	"Suppliér Details", "Supplíer Details", "Sup plier Details", "S u p p l i e r Details", "Vend or Details",
	"Suррlier Details", "Supplіer Details", "Ѕupplier Details", "Vendoг Details", "νendor Details",
	"Supplıer Details", "Տupplier Details", "Sսpplier Details", "Venδor Details",
	"Suρρlier Details", "Σupplier Details", "Manufacturеr Info", "Customеr Details", "Companу Info",
}

func mxLine(n int, cells ...string) string {
	return "L" + strconv.Itoa(n) + ": " + strings.Join(cells, " | ") + "\n"
}

var matrixRoutePositions = []struct {
	name  string
	build func(h string) string
}{
	{"first line", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Part", h, "Qty") + mxLine(2, "Housing", "Bellweather Ostrander", "4") + mxLine(3, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"after quotation no", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Quotation", "No. 4471") + mxLine(2, "Part", h, "Qty") + mxLine(3, "Housing", "Bellweather Ostrander", "4") + mxLine(4, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"after date page line", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Date", "2026-11-01", "Page 1") + mxLine(2, "Part", h, "Qty") + mxLine(3, "Housing", "Bellweather Ostrander", "4") + mxLine(4, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"second table after blank line", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Part", "Qty") + mxLine(2, "Seal", "3") + "\n" + mxLine(3, "Part", h, "Qty") + mxLine(4, "Housing", "Bellweather Ostrander", "4") + mxLine(5, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"directly after a table", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Part", "Qty") + mxLine(2, "Seal", "3") + mxLine(3, "Part", h, "Qty") + mxLine(4, "Housing", "Bellweather Ostrander", "4") + mxLine(5, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"item header after a table", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Part", "Qty") + mxLine(2, "Seal", "3") + mxLine(3, "Item", h, "Qty") + mxLine(4, "Housing", "Bellweather Ostrander", "4") + mxLine(5, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"after a one-cell title", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\nL1: Bill of materials\n" + mxLine(2, "Part", h, "Qty") + mxLine(3, "Housing", "Bellweather Ostrander", "4") + mxLine(4, "Gasket", "Tarquin Oddleigh", "5")
	}},
	{"continuation page", func(h string) string {
		return "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Part", "Supplier", "Qty") + mxLine(2, "Seal", "Wren Quillfeather", "3") +
			"=== FILE 1 PAGE 2 ===\n" + mxLine(1, "Part", h, "Qty") + mxLine(2, "Housing", "Bellweather Ostrander", "4") + mxLine(3, "Gasket", "Tarquin Oddleigh", "5")
	}},
}

type matrixRoute struct {
	name string
	run  func(t *testing.T, text string) (typedRun, int, map[string]any)
}

func matrixRoutes() []matrixRoute {
	return []matrixRoute{
		{"extract-media", func(t *testing.T, text string) (typedRun, int, map[string]any) {
			run := typedHarness(t, &simulatedOCR{text: text})
			code, out := postMediaKeyed(t, run)
			return run, code, out
		}},
		{"extract", func(t *testing.T, text string) (typedRun, int, map[string]any) {
			run := typedHarness(t, nil)
			code, out := run.hs.doAs(t, "POST", "/v1/products/extract", stringMustJSON(map[string]any{"facts": text, "family": "vehicle_parts"}), map[string]string{"X-API-Key": run.key})
			return run, code, out
		}},
		{"jsonsource", func(t *testing.T, text string) (typedRun, int, map[string]any) {
			run := typedHarness(t, nil)
			code, up := run.hs.doAs(t, "POST", "/v1/sources", stringMustJSON(map[string]any{"facts": text, "family": "vehicle_parts"}), map[string]string{"X-API-Key": run.key})
			if code != 201 {
				return run, code, up
			}
			c, out := run.hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, map[string]string{"X-API-Key": run.key})
			return run, c, out
		}},
	}
}

var matrixC4Headers = []string{
	"Approved Supplier", "Preferred Vendor", "Supplier 1", "Supplier A", "Supplier Code 2", "Vendor ID 2", "Supplier Location",
	"Supplier Region", "Supplier Tel", "Vendor Email", "Our Supplier", "Supplier Plant", "Vendor Ltd", "Supplier (EU)",
}

func TestPartyHeaderMatrixLeakHalfOnTheThreeRoutes(t *testing.T) {
	frags := []string{"Bellweather", "Ostrander", "Tarquin", "Oddleigh"}
	all := append([]string{}, matrixHeaderVariants...)
	all = append(all, matrixC4Headers...)
	for _, rt := range matrixRoutes() {
		for _, pos := range matrixRoutePositions {
			for hi, h := range all {
				// the older variants are sampled at the less likely positions; the C4 headers never are
				if hi < len(matrixHeaderVariants) && pos.name != "first line" && pos.name != "after quotation no" && pos.name != "directly after a table" && hi%5 != 0 {
					continue
				}
				text := pos.build(h)
				run, code, out := rt.run(t, text)
				switch {
				case code >= 400 && code < 500:
					// a refusal may follow a protected send; the names check below is the judge
				case code == 200 || code == 201:
					if providerCalls(run) == 0 {
						t.Errorf("%s / %s / %q: answered %d with no provider call", rt.name, pos.name, h, code)
					}
				default:
					t.Errorf("%s / %s / %q: unexpected status %d", rt.name, pos.name, h, code)
				}
				all := run.allRequests() + stringMustJSON(out)
				for _, f := range frags {
					if strings.Contains(all, f) {
						t.Errorf("%s / %s / %q: %q reached the provider or the answer", rt.name, pos.name, h, f)
						break
					}
				}
			}
		}
	}
}

func TestPartyHeaderMatrixPreserveHalfOnTheThreeRoutes(t *testing.T) {
	rows := mxLine(3, "Contact Spring", "Casting", "Ostrander Customer Services", "Norway") +
		mxLine(4, "Owner's Manual Holder", "Machining", "Quillfeather Supplier Holdings", "Greece") +
		mxLine(5, "Authority Plating", "Stamping", "Bellweather Ostrander", "Egypt") +
		mxLine(6, "Customer Specific Coating", "Welding", "Tarquin Oddleigh", "Serbia") +
		mxLine(7, "Designer Hook", "Casting", "Wren Quillfeather", "Vietnam")
	hdr := mxLine(2, "Part", "Process", "Supplier", "Country")
	texts := map[string]string{
		"after quotation no": "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Quotation", "No. 4471") + hdr + rows,
		"second table":       "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Part", "Qty") + "\n" + hdr + rows,
	}
	// AMENDMENT 2: the table region is tainted; countries (Greece and Serbia
	// included) reach the provider, part names and suppliers do not.
	keep := []string{"Norway", "Greece", "Egypt", "Serbia", "Vietnam"}
	gone := []string{"Bellweather", "Ostrander", "Tarquin", "Oddleigh", "Quillfeather", "Wren",
		"Contact Spring", "Owner's Manual Holder", "Authority Plating", "Customer Specific Coating", "Designer Hook"}
	for _, rt := range matrixRoutes() {
		for pos, text := range texts {
			run, code, out := rt.run(t, text)
			if code != 200 && code != 201 {
				t.Errorf("%s / %s: refused: %d", rt.name, pos, code)
				continue
			}
			sent := run.userTexts(0)
			for _, k := range keep {
				if !strings.Contains(sent, k) {
					t.Errorf("%s / %s: %q did not reach the provider", rt.name, pos, k)
				}
			}
			all := run.allRequests() + stringMustJSON(out)
			for _, g := range gone {
				if strings.Contains(all, g) {
					t.Errorf("%s / %s: %q reached the provider", rt.name, pos, g)
				}
			}
		}
	}
}

func TestPartyHeaderMatrixSingleColumnHeaderOnTheThreeRoutes(t *testing.T) {
	frags := []string{"Bellweather", "Ostrander", "Tarquin", "Oddleigh"}
	for _, rt := range matrixRoutes() {
		for _, h := range append(append([]string{}, matrixC4Headers...), "Vendor Details", "Suppliers") {
			text := "=== FILE 1 PAGE 1 ===\nL1: " + h + "\nL2: Bellweather Ostrander\nL3: Tarquin Oddleigh\n"
			run, code, out := rt.run(t, text)
			switch {
			case code >= 400 && code < 500:
				// a refusal may follow a protected send; the names check below is the judge
			case code == 200 || code == 201:
				if providerCalls(run) == 0 {
					t.Errorf("%s / single column / %q: answered with no provider call", rt.name, h)
				}
			default:
				t.Errorf("%s / single column / %q: status %d", rt.name, h, code)
			}
			all := run.allRequests() + stringMustJSON(out)
			for _, f := range frags {
				if strings.Contains(all, f) {
					t.Errorf("%s / single column / %q: %q reached the provider or the answer", rt.name, h, f)
					break
				}
			}
		}
	}
}

func TestPartyHeaderMatrixDataRowsWithAValueCellStayDataOnTheThreeRoutes(t *testing.T) {
	texts := map[string]string{
		"country value": "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Part", "Process", "Country") + mxLine(2, "Contact Spring", "Casting", "Vietnam") + mxLine(3, "Gasket", "Welding", "Norway"),
		"number value":  "=== FILE 1 PAGE 1 ===\n" + mxLine(1, "Part", "Qty", "Process") + mxLine(2, "Owner's Manual Holder", "4", "Machining") + mxLine(3, "Gasket", "5", "Stamping"),
	}
	// AMENDMENT 2: a party word in a data cell taints the region too; the closed
	// values stay, the part names do not.
	keep := map[string][]string{
		"country value": {"Vietnam", "Norway"},
		"number value":  {"| 4 |", "| 5 |"},
	}
	gone := []string{"Contact Spring", "Owner's Manual Holder", "Gasket"}
	for _, rt := range matrixRoutes() {
		for name, text := range texts {
			run, code, _ := rt.run(t, text)
			if code != 200 && code != 201 {
				t.Errorf("%s / %s: refused with %d", rt.name, name, code)
				continue
			}
			sent := run.userTexts(0)
			for _, k := range keep[name] {
				if !strings.Contains(sent, k) {
					t.Errorf("%s / %s: %q did not reach the provider", rt.name, name, k)
				}
			}
			for _, g := range gone {
				if strings.Contains(sent, g) {
					t.Errorf("%s / %s: %q reached the provider", rt.name, name, g)
				}
			}
		}
	}
}
