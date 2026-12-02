package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
	"github.com/xuri/excelize/v2"
)

// #1213: the demo parts lists for 4 Dec, rebuilt from the pinned examples
// (the owner's files are not in the repo), go through Check a product as a
// signed-in person does: upload, read, check. None is refused, the product
// and part names reach the engine as written, and plant names do not.

var demoFileHeader = []string{"Product", "Family", "Line", "Part no.", "Type", "Name", "Qty", "Country", "Plant", "Group", "Plant capabilities"}

// demoFileRows writes a pinned example's product as a parts list.
func demoFileRows(t *testing.T, id string) (rows [][]string, product domain.Product) {
	t.Helper()
	d := findDemoByID(mustDemos(t), id)
	if d == nil {
		t.Fatalf("demo %s missing", id)
	}
	var in struct {
		Product domain.Product `json:"product"`
		Family  string         `json:"family"`
	}
	if err := json.Unmarshal(d.Predict, &in); err != nil {
		t.Fatal(err)
	}
	p := in.Product
	caps := map[string]string{}
	country := map[string]string{}
	plant := map[string]string{}
	for _, pl := range p.Plants {
		caps[pl.ID], country[pl.ID], plant[pl.ID] = strings.Join(pl.Capabilities, "; "), pl.Country, pl.Name
	}
	rows = [][]string{demoFileHeader}
	for i, c := range p.Components {
		rows = append(rows, []string{p.Name, in.Family, "1", "P-" + string(rune('A'+i)), "Component", c.Name, "1", c.MadeIn, plant[c.Plant], c.Group, caps[c.Plant]})
	}
	for _, o := range p.Operations {
		rows = append(rows, []string{p.Name, in.Family, "1", "", "Operation", o.Name, "", country[o.Plant], plant[o.Plant], o.Group, caps[o.Plant]})
	}
	return rows, p
}

func demoXLSX(t *testing.T, rows [][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	for i, r := range rows {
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

func demoCSV(rows [][]string) []byte {
	var b strings.Builder
	for _, r := range rows {
		cells := make([]string, len(r))
		for i, c := range r {
			if strings.ContainsAny(c, ",\"") {
				c = `"` + strings.ReplaceAll(c, `"`, `""`) + `"`
			}
			cells[i] = c
		}
		b.WriteString(strings.Join(cells, ",") + "\n")
	}
	return []byte(b.String())
}

// demoPredictBody is what Check a product sends for an unchanged file.
func demoPredictBody(draft map[string]any) map[string]any {
	product, _ := draft["product"].(map[string]any)
	name, _ := product["name"].(string)
	body := map[string]any{"date": "2026-12-02", "product": product, "source_id": draft["source_id"], "source_expires_at": draft["expires_at"], "jurisdiction": "us", "display_name": name}
	if f, _ := draft["family"].(string); f != "" {
		body["family"] = f
		return body
	}
	var facts strings.Builder
	facts.WriteString("Product: " + name + ".\n\nParts:\n")
	comps, _ := product["components"].([]any)
	for _, c := range comps {
		m := c.(map[string]any)
		facts.WriteString("- " + m["name"].(string) + ": made in " + m["made_in"].(string) + "\n")
	}
	body["facts"] = facts.String()
	return body
}

func TestDemoPartsListsCheckFromTheFile(t *testing.T) {
	type file struct {
		name string
		rows func(t *testing.T) ([][]string, domain.Product)
	}
	fromDemo := func(id string) func(t *testing.T) ([][]string, domain.Product) {
		return func(t *testing.T) ([][]string, domain.Product) { return demoFileRows(t, id) }
	}
	files := []file{
		{"01-led-tub-light", fromDemo("tublight-2025")},
		{"02-pcr-analyzer", fromDemo("pcr-analyzer-2023")},
		{"03-integrated-circuit", fromDemo("integrated-circuit-2023")},
		{"04-paper-napkins", fromDemo("paper-napkins-2024")},
	}
	for _, f := range files {
		for _, kind := range []string{"csv", "xlsx"} {
			t.Run(f.name+"."+kind, func(t *testing.T) {
				rows, want := f.rows(t)
				data, mime := demoCSV(rows), "text/csv"
				if kind == "xlsx" {
					data, mime = demoXLSX(t, rows), xlsxMIME
				}
				var mu sync.Mutex
				var sent []string
				hs, _, _ := teamsHarness(t, func(d *Deps) {
					d.StrictAuth, d.CaseOwnership = true, true
					enableWorkflowPrivacy(t, d)
					guarded := d.Privacy.GuardModel(llm.FakeText(emptyTextAnswer), "source-files")
					d.MediaExtractor = extract.New(guarded, "m")
					d.Extractor = extract.New(guarded, "m")
					idx := retrieval.NewBM25([]domain.Ruling{{ID: "N350002", Facts: "A heat gun motor is made in Thailand.\n", Holding: "Thailand."}}, engine.PrecedentText)
					model := d.Privacy.GuardModel(&llm.Fake{Respond: func(r llm.Request) (llm.Response, error) {
						mu.Lock()
						sent = append(sent, stringMustJSON(r))
						mu.Unlock()
						return llm.Response{Text: `{"origin_country":"China","essential_character":"x","decisive_step":"y","flip":null,"confidence":0.97,"reasoning":"z"}`}, nil
					}}, "engine")
					d.Engine = engine.New(model, idx, engine.Options{Model: "gemini-4-argon", K: 1, MaxOutputTokens: 8000})
				})
				body, ct := mediaBody(t, []upload{{f.name + "." + kind, mime, data}}, nil)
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
				c, draft := hs.doAs(t, "POST", "/v1/sources/"+up["source_id"].(string)+"/extract", `{}`, user("zoe"))
				if c != 200 {
					t.Fatalf("read %d %v", c, draft)
				}
				comps, _ := sub(t, draft, "product", "components").([]any)
				if len(comps) != len(want.Components) {
					t.Fatalf("%d parts read, want %d: %s", len(comps), len(want.Components), stringMustJSON(draft["product"]))
				}
				pc, out := hs.doAs(t, "POST", "/v1/cases/predict", stringMustJSON(demoPredictBody(draft)), user("zoe"))
				if pc != 201 {
					t.Fatalf("check %d %v", pc, out)
				}
				mu.Lock()
				defer mu.Unlock()
				all := strings.Join(sent, "\n")
				for _, n := range append([]string{want.Name}, componentNames(want)...) {
					if !strings.Contains(all, n) {
						t.Errorf("%q did not reach the engine as written", n)
					}
				}
				for _, pl := range want.Plants {
					if strings.Contains(all, pl.Name) {
						t.Errorf("plant name %q reached the engine", pl.Name)
					}
				}
			})
		}
	}
}

func componentNames(p domain.Product) []string {
	var out []string
	for _, c := range p.Components {
		out = append(out, c.Name)
	}
	return out
}
