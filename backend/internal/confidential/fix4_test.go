package confidential

import (
	"context"
	"strings"
	"testing"
)

func fix4Output(t *testing.T, text string, inv *Inventory) (string, []Span) {
	t.Helper()
	detected, err := NewDetector(NewNER()).Detect(context.Background(), text, inv)
	if err != nil {
		t.Fatalf("detection failed: %v", err)
	}
	out, err := Apply(text, detected.Spans, func(Class, string) (string, error) { return "<redacted>", nil })
	if err != nil {
		t.Fatalf("replacement failed: %v", err)
	}
	return out, detected.Spans
}

func TestFix4DescriptorBoundariesPreserveLegalValues(t *testing.T) {
	cases := map[string]string{
		"json value":           `{"material": "Vietnam Cotton Fabric", "qty": 4}`,
		"json array":           `[{"origin":"Vietnam Cotton"},{"origin":"Thailand Wool"}]`,
		"escaped json":         `{"payload":"{\"material\":\"Vietnam Cotton Fabric\",\"qty\":4}"}`,
		"normalized value":     `{"material":"Ｖｉｅｔｎａｍ Ｃｏｔｔｏｎ Ｆａｂｒｉｃ","qty":4}`,
		"compatibility quotes": "{＂material＂:＂Vietnam Cotton Fabric＂,＂qty＂:4}",
		"tsv":                  "item\tmaterial\tqty\nbolt\tVietnam Cotton\t4",
		"quoted csv":           `bolt,"Vietnam Cotton",4`,
		"single quoted":        `bolt,'Vietnam Cotton',4`,
		"parenthesized":        `(Vietnam Cotton Fabric); [Thailand Wool Yarn]`,
		"pipe":                 `| bolt | Vietnam Cotton Fabric | 4 |`,
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			out, spans := fix4Output(t, text, nil)
			if out != text || len(spans) != 0 {
				t.Fatalf("a bounded material descriptor changed: spans=%v output=%q", spans, out)
			}
		})
	}
}

func TestFix4PartyRoleLabelsCannotBecomeDescriptors(t *testing.T) {
	roles := []string{"Customer", "Buyer", "Seller", "Consignee", "Shipper", "Supplier", "Vendor", "Importer", "Exporter", "Manufacturer", "Company", "Signatory", "Representative", "Customer Name", "customer_name", "customerName", "supplier_contact"}
	for _, role := range roles {
		for _, shape := range []string{"line", "json", "single quoted json", "escaped json"} {
			t.Run(role+"/"+shape, func(t *testing.T) {
				var prefix string
				switch shape {
				case "line":
					prefix = role + ": Jordan Steel\n"
				case "json":
					prefix = `{"` + role + `":"Jordan Steel"}` + "\n"
				case "single quoted json":
					prefix = `{'` + role + `':'Jordan Steel'}` + "\n"
				case "escaped json":
					prefix = `{\"` + role + `\":\"Jordan Steel\"}` + "\n"
				}
				text := prefix + "Origin: Vietnam\nHTS 8517.62\nUSD 100\n30%"
				out, spans := fix4Output(t, text, nil)
				if strings.Contains(out, "Jordan Steel") || len(spans) == 0 {
					t.Fatalf("party value survived its role label: %q", out)
				}
				start, covered := strings.Index(text, "Jordan Steel"), false
				for _, span := range spans {
					covered = covered || span.Start <= start && span.End >= start+len("Jordan Steel")
				}
				if !covered {
					t.Fatalf("party span did not cover the whole name: %v", spans)
				}
				for _, legal := range []string{"Origin: Vietnam", "8517.62", "USD 100", "30%"} {
					if !strings.Contains(out, legal) {
						t.Errorf("legal value %q lost beside party field: %q", legal, out)
					}
				}
			})
		}
	}
}

func TestFix4PartyRoleColumnsAndDescriptorsStaySeparate(t *testing.T) {
	for _, sep := range []string{",", "\t", "|"} {
		for _, role := range []string{"customer", "customer_name", "supplier", "contact", "shipper", "signatory"} {
			t.Run(role+"/"+sep, func(t *testing.T) {
				text := strings.Join([]string{role, "material", "origin", "qty"}, sep) + "\n" + strings.Join([]string{"Jordan Steel", "Vietnam Cotton Fabric", "Vietnam", "4"}, sep)
				out, _ := fix4Output(t, text, nil)
				if strings.Contains(out, "Jordan Steel") {
					t.Fatalf("role column exposed the party value: %q", out)
				}
				if !strings.Contains(out, "Vietnam Cotton Fabric") || !strings.Contains(out, sep+"Vietnam"+sep+"4") {
					t.Fatalf("material/origin row meaning changed: %q", out)
				}
			})
		}
	}
	text := "\"customer\",\"material\"\n\"Jordan Steel\",\"Vietnam Cotton Fabric\""
	out, _ := fix4Output(t, text, nil)
	if strings.Contains(out, "Jordan Steel") || !strings.Contains(out, "Vietnam Cotton Fabric") {
		t.Fatalf("quoted two-column table confused roles and facts: %q", out)
	}
}

func TestFix4SameValueUsesFieldRoleAndInventory(t *testing.T) {
	text := `{"material":"Vietnam Cotton","customer":"Vietnam Cotton","origin":"Vietnam","qty":4}`
	out, spans := fix4Output(t, text, nil)
	if !strings.Contains(out, `"material":"Vietnam Cotton"`) || strings.Contains(out, `"customer":"Vietnam Cotton"`) {
		t.Fatalf("descriptor and party fields were conflated: %q", out)
	}
	partyStart := strings.Index(text, `"customer":"`) + len(`"customer":"`)
	covered := false
	for _, span := range spans {
		covered = covered || span.Start <= partyStart && span.End >= partyStart+len("Vietnam Cotton")
	}
	if !covered {
		t.Fatal("no span covers the labelled party")
	}
	inv := NewInventory()
	inv.Add(ClassCompany, "Vietnam Cotton")
	out, _ = fix4Output(t, text, inv)
	if strings.Contains(out, "Vietnam Cotton") || !strings.Contains(out, `"origin":"Vietnam"`) {
		t.Fatalf("known private entity lost priority over descriptor shape: %q", out)
	}
}
