package httpapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
	"github.com/xuri/excelize/v2"
)

// #1238: the parts list built from the pinned integrated circuits example
// (03-integrated-circuit.xlsx, two parts from South Korea) is read, and the
// check from that file then runs instead of being refused as privacy blocked.
func icPartsRows() [][]string {
	const product = "Integrated circuits (flip-chip)"
	caps := "bare_wafer_production; epitaxial_deposition; front_end_wafer_fab"
	return [][]string{
		pcrPartsHeader,
		{product, "semiconductor_devices", "1", "W-1", "Component", "Monocrystalline silicon wafer", "1", "South Korea", "kr", "bare_wafer_production", caps},
		{product, "semiconductor_devices", "1", "W-2", "Component", "Fabricated integrated circuit wafer", "1", "South Korea", "kr", "front_end_wafer_fab", caps},
		{product, "semiconductor_devices", "1", "", "Operation", "Grow copper pillar bumps, back-grind and cut the wafer into die", "", "China", "cn", "wafer_bumping_dicing", caps + "; wafer_bumping_dicing; final_assembly"},
		{product, "semiconductor_devices", "1", "", "Operation", "Flip-chip the die to the substrate and pack", "", "China", "cn", "final_assembly", caps + "; wafer_bumping_dicing; final_assembly"},
	}
}

func icPartsXLSX(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	for i, r := range icPartsRows() {
		row := make([]any, len(r))
		for j, v := range r {
			row[j] = v
		}
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Sheet1", cell, &row)
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestIntegratedCircuitPartsListChecksFromTheFile(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	var logs bytes.Buffer
	defer func() {
		if t.Failed() {
			t.Log(logs.String())
		}
	}()
	harnessLogger = slog.New(slog.NewTextHandler(&logs, nil))
	defer func() { harnessLogger = nil }()
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(llm.FakeText(emptyTextAnswer), "source-files")
		d.MediaExtractor = extract.New(guarded, "m")
		d.Extractor = extract.New(guarded, "m")
		day := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
		idx := retrieval.NewBM25([]domain.Ruling{
			{ID: "N333677", Date: day("2023-05-01"), Facts: "Integrated circuit wafers are fabricated in South Korea and diced and packaged in China.\n", Holding: "South Korea."},
			{ID: "N350002", Date: day("2023-06-01"), Facts: "A heat gun motor is made in Thailand.\n", Holding: "Thailand."},
		}, engine.PrecedentText)
		model := d.Privacy.GuardModel(&llm.Fake{Respond: func(r llm.Request) (llm.Response, error) {
			mu.Lock()
			sent = append(sent, stringMustJSON(r))
			mu.Unlock()
			return llm.Response{Text: `{"origin_country":"South Korea","essential_character":"wafer","decisive_step":"wafer fabrication in South Korea","flip":null,"confidence":0.97,"reasoning":"As N333677."}`}, nil
		}}, "engine")
		d.Engine = engine.New(model, idx, engine.Options{Model: "gemini-4-argon", K: 2, MaxOutputTokens: 8000})
	})
	body, ct := mediaBody(t, []upload{{"03-integrated-circuit.xlsx", xlsxMIME, icPartsXLSX(t)}}, nil)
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
	id, _ := up["source_id"].(string)
	status, draft := hs.doAs(t, "POST", "/v1/sources/"+id+"/extract", `{}`, user("zoe"))
	if status != 200 {
		t.Fatalf("extract %d %v", status, draft)
	}
	product, _ := draft["product"].(map[string]any)
	if product == nil {
		t.Fatalf("no product in draft %v", draft)
	}
	if raw := stringMustJSON(product); len(tokensIn(raw)) > 0 {
		t.Errorf("the draft shows tokens to a signed-in person: %s", raw)
	}
	family, _ := draft["family"].(string)
	in := map[string]any{"date": "2023-07-28", "product": product, "family": family, "source_id": id, "source_expires_at": draft["expires_at"], "jurisdiction": "us", "display_name": "Integrated circuits (flip-chip)"}
	c, out := hs.doAs(t, "POST", "/v1/cases/predict", stringMustJSON(in), user("zoe"))
	if c != 201 {
		t.Fatalf("predict %d %v", c, out)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) == 0 {
		t.Fatal("no model call")
	}
}
