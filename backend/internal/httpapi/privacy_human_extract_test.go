package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/xuri/excelize/v2"
)

// #1152: a signed-in person who imports a parts list sees the names from
// their own file, not [COMPANY_…] tokens.
func TestHumanImportShowsTheRealNames(t *testing.T) {
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
		echo := &llm.Fake{Respond: func(req llm.Request) (llm.Response, error) {
			name := "X"
			if tok := tokensIn(stringMustJSON(req)); len(tok) > 0 {
				name = tok[0] + " gas heater"
			}
			return llm.Response{Text: `{"product":"` + name + `","components":[],"operations":[],"plants":[],"stated_component_count":null,"notes":[]}`}, nil
		}}
		guarded := d.Privacy.GuardModel(echo, "source-files")
		d.MediaExtractor = extract.New(guarded, "m")
		d.Extractor = extract.New(guarded, "m")
	})
	f := excelize.NewFile()
	rows := [][]any{
		{"Bellweather Ostrander gas heater"},
		{"Part", "Country", "Qty", "Supplier"},
		{"Burner", "China", 1, "Quillfeather Holdings Ltd"},
		{"Housing", "Vietnam", 1, "Tarquin Oddleigh"},
	}
	for i, r := range rows {
		r := r
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Sheet1", cell, &r)
	}
	b, _ := f.WriteToBuffer()
	body, ct := mediaBody(t, []upload{{"bom.xlsx", xlsxMIME, b.Bytes()}}, nil)
	req := httptest.NewRequest("POST", "/v1/sources", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	for k, v := range user("zoe") {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	var up map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &up)
	if rec.Code != 201 {
		t.Fatalf("upload %d %s", rec.Code, rec.Body.String())
	}
	h := user("zoe")
	h["Content-Type"] = "application/json"
	code, out := hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, h)
	raw, _ := json.Marshal(out)
	t.Logf("%d %s", code, raw)
	if code != 200 || strings.Contains(string(raw), "_") && len(tokensIn(string(raw))) > 0 {
		t.Fatalf("extract shows tokens: %d %s", code, raw)
	}
}
