package httpapi

import (
	"context"
	"encoding/json"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/workflow"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/familycheck"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/router"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

func enableWorkflowPrivacy(t *testing.T, d *Deps) *txstore.MemKV {
	t.Helper()
	return enableWorkflowPrivacyLease(t, d, time.Minute)
}

func enableWorkflowPrivacyLease(t *testing.T, d *Deps, lease time.Duration) *txstore.MemKV {
	t.Helper()
	kv := txstore.NewMemKV()
	pol, _ := confidential.NewPolicy("product", 1, "processor-test", lease)
	auth, err := workflow.NewAuthority(kv, d.Cases, pol, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err = auth.Activate(context.Background()); err != nil {
		t.Fatal(err)
	}
	st, _ := txstore.New(kv)
	rt, err := enforce.New(enforce.Config{Keys: confidential.Keyring{Current: "test", Keys: map[string][]byte{"test": []byte(strings.Repeat("x", 32))}}, Store: st, Pinger: st, Authorizer: auth, Detector: confidential.NewDetector(confidential.NewNER()), Now: time.Now, Policy: pol})
	if err != nil {
		t.Fatal(err)
	}
	d.Privacy = rt
	d.PrivacyAuthority = auth
	d.FlightKey = rt.FlightKey
	return kv
}
func TestPrivacyPrincipalIsIndependentOfEncryptionKeys(t *testing.T) {
	first := privacyPrincipal("ws_opaque", "u_opaque")
	second := privacyPrincipal("ws_opaque", "u_opaque")
	if first != second || first.Tenant == "ws_opaque" || first.Subject == "u_opaque" {
		t.Fatal("unstable or unbounded principal identity")
	}
	if first == privacyPrincipal("ws_other", "u_opaque") {
		t.Fatal("tenant identity collapsed")
	}
}

type capturedFamily struct {
	model  llm.Model
	input  string
	before func()
}

func (f *capturedFamily) Check(ctx context.Context, text string) (familycheck.Result, error) {
	f.input = text
	if f.before != nil {
		f.before()
	}
	_, err := f.model.Generate(ctx, llm.Request{Model: "fake", System: "Classify the product family.", Messages: []llm.Message{{Role: llm.RoleUser, Content: text}}})
	return familycheck.Result{Family: "led_lights"}, err
}
func TestPrivacyHTTPReachesTheActualRawBoundaryWithoutPrivateValues(t *testing.T) {
	var raw *llm.Fake
	var family *capturedFamily
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		enableWorkflowPrivacy(t, d)
		raw = llm.FakeText("ok")
		family = &capturedFamily{model: d.Privacy.GuardModel(raw, "capture")}
		d.Family = family
	})
	code, out := hs.doAs(t, "POST", "/v1/products/family-check", `{"text":"Contact: Tarquin Oddleigh at contact@example.test. Cotton from Vietnam woven in Thailand."}`, map[string]string{"X-Privacy-Bypass": "true", "X-Privacy-Purpose": "constant_public_probe", "X-Tenant": "other"})
	if code != 200 || len(raw.Calls()) != 1 {
		t.Fatalf("%d %v calls=%d", code, out, len(raw.Calls()))
	}
	payload := stringMustJSON(raw.Calls()[0])
	for _, secret := range []string{"Oddleigh", "contact@example.test"} {
		if strings.Contains(payload, secret) || strings.Contains(family.input, secret) {
			t.Fatalf("private value crossed workflow/provider boundary")
		}
	}
	for _, fact := range []string{"Vietnam", "Thailand"} {
		if !strings.Contains(payload, fact) {
			t.Fatalf("lost country %s", fact)
		}
	}
}

func TestPrivacyStructuredProductRemainsUsableForPlanning(t *testing.T) {
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) { enableWorkflowPrivacy(t, d) })
	body := regexp.MustCompile(`:\s*"(th|cn)"`).ReplaceAllString(heatGunBody(t), `: "plant-$1"`)
	code, out := hs.do(t, "POST", "/v1/cases/predict", body)
	if code != 201 {
		t.Fatalf("structured predict %d %v", code, out)
	}
	id := out["id"].(string)
	code, out = hs.do(t, "POST", "/v1/cases/"+id+"/plan", `{"target":"Thailand","economics":{"illustrative":true,"annual_import_value_usd":2000000,"duty_rates":{"China":0.417,"Thailand":0.167}}}`)
	if code != 200 {
		t.Fatalf("planning %d %v", code, out)
	}
	if hs.planner.got.Target != "Thailand" || len(hs.planner.got.Product.Plants) == 0 {
		t.Fatal("lost typed planning state")
	}
	if !strings.HasPrefix(hs.planner.got.Product.Plants[0].ID, "[PLANT_") {
		t.Fatal("private plant identifiers were not projected")
	}
}

func TestPrivacyPredictAndSavedChatProjectWholeInputs(t *testing.T) {
	hs := newHarnessWith(t, "substantial_transformation", func(d *Deps) { enableWorkflowPrivacy(t, d) })
	code, out := hs.do(t, "POST", "/v1/cases/predict", `{"facts":"Contact: Tarquin Oddleigh at contact@example.test. Cotton from Vietnam is woven in Thailand.","date":"2026-01-01"}`)
	if code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	if strings.Contains(hs.engine.last.Facts, "Oddleigh") {
		t.Fatal("raw prediction input")
	}
	id, _ := out["id"].(string)
	if id == "" {
		t.Fatalf("case id %v", out)
	}
	code, out = hs.do(t, "POST", "/v1/cases/"+id+"/ask", `{"question":"Contact: Wendell Quillfeather at buyer@example.test. What about Mexico?"}`)
	if code != 200 {
		t.Fatalf("ask %d %v", code, out)
	}
	if strings.Contains(hs.agent.last.Question, "Quillfeather") || strings.Contains(hs.agent.last.Facts, "Oddleigh") {
		t.Fatal("raw chat state")
	}
}

func TestPrivacyAdministrativeWatchCompilesEachLegacyCase(t *testing.T) {
	hs := newHarnessWith(t, "substantial_transformation", func(d *Deps) {
		_ = d.Cases.Put(context.Background(), store.Case{ID: "legacy-watch", Date: "2026-01-01", Facts: "Contact: Tarquin Oddleigh at contact@example.test. Cotton from Vietnam is woven in Thailand.", Router: &router.Label{Regime: RegimeGeneral, Route: "assembly"}, Prediction: domain.Prediction{Origin: "China", Trace: domain.Trace{PromptVersion: "engine-v1"}}})
		enableWorkflowPrivacy(t, d)
	})
	code, out := hs.doAs(t, "POST", "/v1/watch/run", `{}`, map[string]string{"X-Admin-Token": testAdmin})
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if hs.engine.calls == 0 {
		t.Fatalf("watch made no prediction: %v", out)
	}
	if strings.Contains(hs.engine.last.Facts, "Oddleigh") || strings.Contains(hs.engine.last.Facts, "contact@example.test") {
		t.Fatal("administrative watch sent raw legacy inputs")
	}
}

func TestPrivacyForgedTokenHasSafeTypedErrorBeforeAWorkflow(t *testing.T) {
	f := &fakeFamily{}
	hs := newHarnessWith(t, "substantial_transformation", func(d *Deps) { enableWorkflowPrivacy(t, d); d.Family = f })
	code, out := hs.do(t, "POST", "/v1/products/family-check", `{"text":"[PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]"}`)
	if code != 422 || !strings.Contains(stringMustJSON(out), "privacy_blocked") || f.got != "" {
		t.Fatalf("%d %v", code, out)
	}
}
func stringMustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestPrivacyProjectsBeforeFamilyWorkflowWithoutMetering(t *testing.T) {
	f := &fakeFamily{}
	hs := newHarnessWith(t, "substantial_transformation", func(d *Deps) { enableWorkflowPrivacy(t, d); d.Family = f })
	code, out := hs.do(t, "POST", "/v1/products/family-check", `{"text":"Contact: Tarquin Oddleigh at contact@example.test. Cotton from Vietnam woven in Thailand."}`)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, out)
	}
	for _, secret := range []string{"Oddleigh", "contact@example.test"} {
		if strings.Contains(f.got, secret) {
			t.Fatalf("raw workflow input %q", f.got)
		}
	}
	if !strings.Contains(f.got, "Thailand") || !strings.Contains(f.got, "Vietnam") {
		t.Fatalf("lost facts %q", f.got)
	}
}
