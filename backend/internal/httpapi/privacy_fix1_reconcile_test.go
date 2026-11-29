package httpapi

import (
	"context"
	"encoding/json"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"strings"
	"testing"
)

func TestImportedReplacementProductHonorsOmittedFactsAndHolding(t *testing.T) {
	for _, variant := range []string{"countries", "operations", "plant-references", "unchanged-replacement", "explicit-facts", "facts-only", "explicit-economics", "source-only"} {
		t.Run(variant, func(t *testing.T) {
			keys := apikey.New(apikey.NewMemory())
			key, _, _ := keys.Issue(context.Background(), "reconcile source", 100)
			var raw *llm.Fake
			hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
				d.APIKeys = keys
				enableWorkflowPrivacy(t, d)
				raw = llm.FakeText("ok")
				d.Engine = &importCapture{m: d.Privacy.GuardModel(raw, "reconcile"), base: &fakeEngine{conf: .97}}
			})
			var source map[string]any
			_ = json.Unmarshal([]byte(heatGunBody(t)), &source)
			old := "The motor is manufactured in China and assembled in Thailand."
			source["facts"] = old
			source["current_origin"] = map[string]any{"country": "China", "ruling": "N350001"}
			source["economics"] = map[string]any{"illustrative": true, "annual_import_value_usd": float64(100000), "duty_rates": map[string]any{"China": .2}}
			body, _ := json.Marshal(source)
			headers := map[string]string{"X-API-Key": key}
			code, ref := hs.doAs(t, "POST", "/v1/sources", string(body), headers)
			if code != 201 {
				t.Fatal(code, ref)
			}
			var request map[string]any
			_ = json.Unmarshal([]byte(heatGunBody(t)), &request)
			delete(request, "facts")
			delete(request, "current_origin")
			delete(request, "economics")
			request["source_id"] = ref["source_id"]
			product := request["product"].(map[string]any)
			switch variant {
			case "countries":
				for _, p := range product["plants"].([]any) {
					p.(map[string]any)["country"] = "Mexico"
				}
				for _, p := range product["components"].([]any) {
					p.(map[string]any)["made_in"] = "Mexico"
				}
			case "plant-references":
				oldID := product["plants"].([]any)[0].(map[string]any)["id"]
				product["plants"].([]any)[0].(map[string]any)["id"] = "revised-plant"
				for _, p := range product["components"].([]any) {
					if p.(map[string]any)["plant"] == oldID {
						p.(map[string]any)["plant"] = "revised-plant"
					}
				}
				for _, p := range product["operations"].([]any) {
					if p.(map[string]any)["plant"] == oldID {
						p.(map[string]any)["plant"] = "revised-plant"
					}
				}
			case "explicit-economics":
				request["economics"] = map[string]any{"illustrative": true, "annual_import_value_usd": float64(200000), "duty_rates": map[string]any{"China": .1}}
			case "operations":
				product["operations"].([]any)[0].(map[string]any)["name"] = "Precision assembly and final testing"
			case "explicit-facts":
				request["facts"] = "New manufacturing narrative: the motor is manufactured and assembled in Mexico."
				request["current_origin"] = map[string]any{"country": "Mexico", "ruling": "N350002"}
			case "facts-only":
				delete(request, "product")
				request["facts"] = "Fresh narrative: components are manufactured and assembled in Mexico."
			case "source-only":
				request = map[string]any{"source_id": ref["source_id"], "date": "2026-01-01"}
			}
			encoded, _ := json.Marshal(request)
			code, out := hs.doAs(t, "POST", "/v1/cases/predict", string(encoded), headers)
			if code != 201 {
				t.Fatal(code, out)
			}
			if len(raw.Calls()) != 1 {
				t.Fatal("no actual raw capture")
			}
			var sent domain.Case
			if e := json.Unmarshal([]byte(raw.Calls()[0].Messages[0].Content), &sent); e != nil {
				t.Fatal(e)
			}
			switch variant {
			case "source-only":
				if !strings.Contains(sent.Facts, old) || out["current_origin"] == nil || out["economics"] == nil {
					t.Fatal("source-only baseline lost")
				}
			case "explicit-facts":
				if !strings.Contains(sent.Facts, "New manufacturing narrative") || strings.Contains(sent.Facts, old) {
					t.Fatal("explicit facts replaced by baseline")
				}
				if !strings.Contains(stringMustJSON(out["current_origin"]), "Mexico") {
					t.Fatal("explicit holding lost")
				}
			default:
				if variant == "explicit-economics" {
					if out["economics"].(map[string]any)["annual_import_value_usd"] != float64(200000) {
						t.Fatal("explicit costs lost")
					}
				} else if out["economics"] != nil {
					t.Fatal("omitted source costs resurrected")
				}
				if strings.Contains(sent.Facts, old) || out["current_origin"] != nil {
					t.Fatalf("obsolete baseline restored to edited/replacement product: %s %v", sent.Facts, out["current_origin"])
				}
				if variant == "countries" && (!strings.Contains(sent.Facts, "Mexico") || strings.Contains(sent.Facts, "China")) {
					t.Fatal("edited countries not rendered")
				}
				if variant == "operations" && !strings.Contains(sent.Facts, "Precision assembly") {
					t.Fatal("edited operation not rendered")
				}
			}
		})
	}
}
