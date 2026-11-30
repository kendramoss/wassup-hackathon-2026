package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// preserveAnswer is what the model reads from the prepared sheet: two parts
// with countries. The file's quantities, units, values and codes are not the
// model's to read; code carries them.
const preserveAnswer = `{"product":"Model read name","components":[{"name":"Housing","country":"Vietnam","group":"","paragraph":1},{"name":"Gearbox","country":"China","group":"","paragraph":1}],"operations":[],"plants":[],"stated_component_count":null,"notes":[]}`

func preserveHarness(t *testing.T) (hs harness, raw *llm.Fake, keys *apikey.Keys) {
	t.Helper()
	keys = apikey.New(apikey.NewMemory())
	hs = newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		raw = llm.FakeText(preserveAnswer)
		guarded := d.Privacy.GuardModel(raw, "preserve")
		d.MediaExtractor = extract.New(guarded, "m")
		d.Extractor = extract.New(guarded, "m")
		d.Engine = &importCapture{m: guarded, base: &fakeEngine{conf: .97}}
	})
	return hs, raw, keys
}

// preserveWorkbook is a real .xlsx with the labelled manufacturing columns the
// old importer read (HTS, annual units, unit price, unit cost, qty), a unit and
// code edition, a product and family column, one unreadable and one missing
// cell, and private supplier/order columns that must never come out.
func preserveWorkbook(t *testing.T, family string) []byte {
	t.Helper()
	f := excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "Heat gun")
	rows := [][]any{
		{"Heat gun bill of materials"},
		{"Product", "Family", "Part", "Country", "Qty", "Unit", "Unit cost (USD)", "HTS", "HTS edition", "Annual units", "Unit price (USD)", "Supplier", "Order"},
		{"Heat gun X7", family, "Housing", "Vietnam", 4, "pcs", "2.50", "8467.21.0030", "HTSUS 2026", 12000, 40, srcSupplier, srcOrder},
		{nil, nil, "Gearbox", "China", "twelve", "kg", nil, "8483.40.5010", "HTSUS 2026", nil, nil, "Brightwater Quillfeather", "PO-48214"},
		{nil, nil, "Battery pack", nil, 0, "pcs", "9.00", nil, nil, nil, nil, srcSupplier, nil},
	}
	for i, r := range rows {
		r := r
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Heat gun", cell, &r)
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func postSourceFields(t *testing.T, hs harness, key string, files []upload, fields map[string]string) (int, map[string]any) {
	t.Helper()
	body, ct := mediaBody(t, files, fields)
	req := httptest.NewRequest(http.MethodPost, "/v1/sources", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	req.Header.Set("X-API-Key", key)
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func draftOf(t *testing.T, hs harness, key string, files []upload, fields map[string]string) map[string]any {
	t.Helper()
	code, up := postSourceFields(t, hs, key, files, fields)
	if code != 201 {
		t.Fatalf("upload %d %v", code, up)
	}
	status, draft := hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, map[string]string{"X-API-Key": key})
	if status != 200 {
		t.Fatalf("extract %d %v", status, draft)
	}
	return draft
}

func sub(t *testing.T, m map[string]any, path ...string) any {
	t.Helper()
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[p]
	}
	return cur
}

func partsOf(t *testing.T, draft map[string]any) []map[string]any {
	t.Helper()
	list, _ := sub(t, draft, "sheet_facts", "parts").([]any)
	var out []map[string]any
	for _, p := range list {
		out = append(out, p.(map[string]any))
	}
	return out
}

// The deterministic money, code, quantity and unit facts of a real workbook
// reach the editable draft (product HTS, economics with file provenance, per
// part quantities/units/values/codes with their row), unreadable and missing
// values are marked, and nothing private leaves.
func TestSourceDraftKeepsSpreadsheetEconomicsCodesAndPartFacts(t *testing.T) {
	hs, raw, keys := preserveHarness(t)
	key := issueSourceKey(t, keys, "owner")
	draft := draftOf(t, hs, key, []upload{{"supplier-costs.xlsx", xlsxMIME, preserveWorkbook(t, "hand_tools")}}, nil)

	if got := sub(t, draft, "product", "hts"); got != "8467.21.00" {
		t.Errorf("product hts %v", got)
	}
	if got := sub(t, draft, "economics", "annual_import_value_usd"); got != float64(480000) {
		t.Errorf("annual import value %v", got)
	}
	if got := sub(t, draft, "economics_sources", "annual_import_value_usd"); got != "file" {
		t.Errorf("economics source %v", got)
	}
	if got := sub(t, draft, "economics_sources", "hts"); got != "file" {
		t.Errorf("hts source %v", got)
	}
	parts := partsOf(t, draft)
	if len(parts) != 3 {
		t.Fatalf("part facts: %v", sub(t, draft, "sheet_facts"))
	}
	housing, gearbox, battery := parts[0], parts[1], parts[2]
	for k, want := range map[string]any{"name": "Housing", "qty": "4", "unit": "pcs", "unit_cost": "2.50", "hts": "8467.21.0030", "hts_edition": "HTSUS 2026", "row": float64(3)} {
		if housing[k] != want {
			t.Errorf("housing %s = %v, want %v", k, housing[k], want)
		}
	}
	if !strings.Contains(stringMustJSON(gearbox["unclear"]), "qty") || !strings.Contains(stringMustJSON(gearbox["missing"]), "unit_cost") {
		t.Errorf("gearbox must say qty is unclear and unit cost missing: %v", gearbox)
	}
	if battery["qty"] != "0" || !strings.Contains(stringMustJSON(battery["missing"]), "hts") || battery["row"] != float64(5) {
		t.Errorf("battery pack: %v", battery)
	}
	if got := sub(t, draft, "sheet_facts", "labels", "unit_cost"); got != "Unit cost (USD)" {
		t.Errorf("the column label as written is kept, got %v", got)
	}
	// The sheet's own product and family columns name the draft, with a source.
	if sub(t, draft, "product", "name") != "Heat gun X7" || draft["name_source"] != "file" {
		t.Errorf("name %v source %v", sub(t, draft, "product", "name"), draft["name_source"])
	}
	if draft["family"] != "hand_tools" || draft["family_source"] != "file" || sub(t, draft, "product", "family") != "hand_tools" {
		t.Errorf("family %v/%v", draft["family"], draft["family_source"])
	}
	wire := stringMustJSON(draft)
	for _, call := range raw.Calls() {
		wire += stringMustJSON(call)
	}
	if l := leaks(wire, srcSupplier, "Zephyrine", srcOrder, "PO-48214", "Quillfeather"); len(l) > 0 {
		t.Errorf("private values leaked: %q", l)
	}
}

// A name typed and a family chosen before the upload beat the sheet's own
// columns and the model's reading, and are said to be the user's.
func TestSourceDraftUserNameAndFamilyBeatTheFileAndModel(t *testing.T) {
	hs, _, keys := preserveHarness(t)
	key := issueSourceKey(t, keys, "owner")
	draft := draftOf(t, hs, key, []upload{{"c.xlsx", xlsxMIME, preserveWorkbook(t, "hand_tools")}}, map[string]string{"name": "My own name", "family": "battery_packs"})
	if sub(t, draft, "product", "name") != "My own name" || draft["name_source"] != nil {
		t.Errorf("typed name %v source %v", sub(t, draft, "product", "name"), draft["name_source"])
	}
	if draft["family"] != "battery_packs" || draft["family_source"] != "given" || sub(t, draft, "product", "family") != "battery_packs" {
		t.Errorf("family %v/%v/%v", draft["family"], draft["family_source"], sub(t, draft, "product", "family"))
	}
	// The economics and code still come from the file under a given family.
	if sub(t, draft, "economics", "annual_import_value_usd") != float64(480000) || sub(t, draft, "product", "hts") != "8467.21.00" {
		t.Errorf("file money lost under a given family: %v", draft["economics"])
	}
}

// A model-read name has its own source, and a file name is never a product name.
func TestSourceDraftNameFromModelIsLabelledAndNeverTheFileName(t *testing.T) {
	hs, _, keys := preserveHarness(t)
	key := issueSourceKey(t, keys, "owner")
	plain := excelize.NewFile()
	_ = plain.SetSheetRow("Sheet1", "A1", &[]any{"Thing", "Place"})
	_ = plain.SetSheetRow("Sheet1", "A2", &[]any{"Housing", "Vietnam"})
	b, _ := plain.WriteToBuffer()
	draft := draftOf(t, hs, key, []upload{{"acme-heat-gun-bom.xlsx", xlsxMIME, b.Bytes()}}, nil)
	if sub(t, draft, "product", "name") != "Model read name" || draft["name_source"] != "ai" {
		t.Errorf("name %v source %v", sub(t, draft, "product", "name"), draft["name_source"])
	}
	if strings.Contains(strings.ToLower(stringMustJSON(draft)), "acme") {
		t.Errorf("file name reached the draft: %s", stringMustJSON(draft))
	}
	if draft["economics"] != nil || sub(t, draft, "product", "hts") != nil && sub(t, draft, "product", "hts") != "" {
		t.Errorf("a sheet with no money or code columns invented some: %v %v", draft["economics"], sub(t, draft, "product", "hts"))
	}
	if !strings.Contains(strings.ToLower(stringMustJSON(draft["warnings"])), "quantit") && !strings.Contains(strings.ToLower(stringMustJSON(draft["warnings"])), "column") {
		t.Errorf("a sheet with no recognised columns must say so: %v", draft["warnings"])
	}
}

// An unknown template is refused before anything is sealed or sent.
func TestSourceUploadRefusesAnUnknownFamilySafely(t *testing.T) {
	hs, raw, keys := preserveHarness(t)
	key := issueSourceKey(t, keys, "owner")
	code, out := postSourceFields(t, hs, key, []upload{{"c.xlsx", xlsxMIME, preserveWorkbook(t, "")}}, map[string]string{"family": "no_such_family"})
	if code != 400 || len(raw.Calls()) != 0 || strings.Contains(stringMustJSON(out), "Zephyrine") {
		t.Fatalf("unknown family: %d %v", code, out)
	}
}

// The draft's source is version-aware. Predicting the unedited reference keeps
// the file's money; a replacement product (an edit) never revives it, and money
// the user supplies wins.
func TestSourceDraftEconomicsFollowTheEditNotTheOldFile(t *testing.T) {
	hs, _, keys := preserveHarness(t)
	key := issueSourceKey(t, keys, "owner")
	draft := draftOf(t, hs, key, []upload{{"c.xlsx", xlsxMIME, preserveWorkbook(t, "hand_tools")}}, nil)
	ref, _ := draft["source_id"].(string)
	if ref == "" {
		t.Fatalf("no draft reference: %v", draft)
	}
	headers := map[string]string{"X-API-Key": key}
	plants, _ := sub(t, draft, "product", "plants").([]any)
	first := plants[0].(map[string]any)
	edited := map[string]any{"name": "Heat gun X7", "plants": []any{first}, "components": []any{map[string]any{"name": "Housing", "made_in": first["country"], "plant": first["id"]}}, "operations": []any{}}
	call := func(body map[string]any) map[string]any {
		t.Helper()
		body["source_id"] = ref
		body["date"] = "2026-11-28"
		code, out := hs.doAs(t, "POST", "/v1/cases/predict", stringMustJSON(body), headers)
		if code != 201 {
			t.Fatalf("predict %d %v for %s", code, out, stringMustJSON(body))
		}
		return out
	}
	if got := sub(t, call(map[string]any{}), "economics", "annual_import_value_usd"); got != float64(480000) {
		t.Errorf("an unedited reference lost the file's money: %v", got)
	}
	if got := call(map[string]any{"product": edited})["economics"]; got != nil {
		t.Errorf("an edited product revived the old file's money: %v", got)
	}
	own := map[string]any{"illustrative": true, "annual_import_value_usd": float64(7), "duty_rates": map[string]any{}, "group_costs": map[string]any{}}
	if got := sub(t, call(map[string]any{"product": edited, "economics": own}), "economics", "annual_import_value_usd"); got != float64(7) {
		t.Errorf("the user's own money lost: %v", got)
	}
}
