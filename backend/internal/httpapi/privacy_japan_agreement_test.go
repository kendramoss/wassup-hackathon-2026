package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpengine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jurisdiction"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func TestPrivacyJapanTypedAgreementSurvivesHTTPPreflightAndSDK(t *testing.T) {
	for _, code := range []string{"JP-UK CEPA", "JP-Thailand EPA"} {
		t.Run(code, func(t *testing.T) {
			var calls, engineCalls int
			var engineErr error
			var wire string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				b, _ := io.ReadAll(r.Body)
				wire = string(b)
				text := `{"outcome":"undetermined","criterion":"NONE","origin_country":"","deciding_rule":"Missing material evidence","confidence":0.5,"reasoning":"Offline recording response.","cited_rulings":[]}`
				_ = json.NewEncoder(w).Encode(map[string]any{"model": "fixture", "choices": []any{map[string]any{"message": map[string]any{"content": text}}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 50, "total_tokens": 150}})
			}))
			defer server.Close()
			keys := apikey.New(apikey.NewMemory())
			key, _, err := keys.Issue(context.Background(), "japan-registry-test", 100)
			if err != nil {
				t.Fatal(err)
			}
			hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
				d.APIKeys = keys
				enableWorkflowPrivacy(t, d)
				raw := llm.NewLiteLLM(server.URL, "synthetic-key", 10*time.Second)
				jp, err := jpengine.NewDefault(d.Privacy.GuardModel(raw, "japan-registry-test"), "fixture", jpengine.DefaultK)
				if err != nil {
					t.Fatal(err)
				}
				d.Jurisdictions = jurisdiction.Default()
				if err = d.Jurisdictions.Register(jurisdiction.Authority{Market: jurisdiction.JP, Agency: "Japan Customs", Rules: "Preferential origin", Precedents: "Japan Customs", Engine: japanPredictFunc(func(ctx context.Context, c domain.Case) (engine.Result, error) {
					engineCalls++
					result, err := jp.Predict(ctx, c)
					engineErr = err
					return result, err
				})}); err != nil {
					t.Fatal(err)
				}
			})
			hsCode := "9113.90"
			if code == "JP-Thailand EPA" {
				hsCode = "9605.00"
			}
			var input map[string]any
			if err := json.Unmarshal([]byte(heatGunBody(t)), &input); err != nil {
				t.Fatal(err)
			}
			product := input["product"].(map[string]any)
			product["plants"].([]any)[0].(map[string]any)["name"] = code
			input["date"] = "2026-11-28"
			input["facts"] = "Company: " + code + ". Contact: Tarquin Oddleigh at person@example.test. Product assembled in Vietnam; material origins not supplied."
			input["japan"] = map[string]any{"agreement": code, "hs": hsCode}
			body, _ := json.Marshal(input)
			status, out := hs.doAs(t, "POST", "/v1/cases/predict", string(body), map[string]string{"X-API-Key": key})
			if status != 201 || calls == 0 {
				t.Fatalf("validated agreement did not reach actual Japan engine: status%d calls%d engine_calls%d engine_error%v response%v", status, calls, engineCalls, engineErr, out)
			}
			if !strings.Contains(wire, strings.ReplaceAll(hsCode, ".", "")) || !strings.Contains(wire, "Vietnam") {
				t.Fatalf("SDK lost the HS code or a decision country: %s", wire)
			}
			if !strings.Contains(wire, code) || strings.Contains(wire, "Oddleigh") || strings.Contains(wire, "person@example.test") {
				t.Fatalf("SDK lost legal agreement or exposed contact: %s", wire)
			}
			var captured struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			if err := json.Unmarshal([]byte(wire), &captured); err != nil {
				t.Fatal(err)
			}
			content := captured.Messages[len(captured.Messages)-1].Content
			parts := strings.SplitN(content, "\nCASE FACTS\n", 2)
			if len(parts) != 2 || strings.Contains(parts[1], code) || !strings.Contains(parts[0], "["+code+" ") {
				t.Fatal("typed citation/private source boundary lost")
			}
			j, _ := out["japan"].(map[string]any)
			if j["agreement"] != code {
				t.Fatalf("typed agreement response changed: %v", j)
			}
		})
	}
}
