package main

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/config"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/spend"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

func getenvOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func goodKey() string { return base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 40))) }

// Startup is deliberately fail-closed: no dedicated key, no server.
func TestStartupRefusesWithoutADedicatedPrivacyKey(t *testing.T) {
	_, err := newPrivacy(context.Background(), config.Config{LLMProvider: config.ProviderFake}, store.NewMemory(), false, getenvOf(nil), quiet())
	if !errors.Is(err, enforce.ErrNotProvisioned) {
		t.Fatalf("want ErrNotProvisioned, got %v", err)
	}
	if h := privacyHint(err); !strings.Contains(h, "origin-proof-privacy-key") || !strings.Contains(h, "no off switch") {
		t.Fatalf("the operator hint must say what to provision: %q", h)
	}
	if h := privacyHint(errors.New("other")); h != "" {
		t.Fatalf("hint for unrelated errors: %q", h)
	}
	_, err = newPrivacy(context.Background(), config.Config{LLMProvider: config.ProviderFake}, store.NewMemory(), false, getenvOf(map[string]string{"PRIVACY_KEY": "c2hvcnQ="}), quiet())
	if !errors.Is(err, enforce.ErrBadKey) {
		t.Fatalf("a short key must be refused: %v", err)
	}
	// no unrelated secret is borrowed as the privacy key
	_, err = newPrivacy(context.Background(), config.Config{LLMProvider: config.ProviderFake, AuditActorKey: strings.Repeat("a", 64), WebhooksSecretKey: strings.Repeat("w", 64), SSOSessionKey: strings.Repeat("s", 64), AdminToken: strings.Repeat("t", 64)},
		store.NewMemory(), false, getenvOf(map[string]string{"AUDIT_ACTOR_KEY": strings.Repeat("a", 64), "WEBHOOKS_SECRET_KEY": strings.Repeat("w", 64), "SSO_SESSION_KEY": strings.Repeat("s", 64), "ADMIN_TOKEN": strings.Repeat("t", 64)}), quiet())
	if !errors.Is(err, enforce.ErrNotProvisioned) {
		t.Fatalf("audit, webhook, session or admin secrets must never become the privacy key: %v", err)
	}
}

func TestFileStartupRefusesLostRequiredPrivacyState(t *testing.T) {
	cs, err := store.NewFile(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = cs.Put(context.Background(), store.Case{ID: "old-tokenized", Facts: "[PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]"}); err != nil {
		t.Fatal(err)
	}
	_, err = newPrivacy(context.Background(), config.Config{LLMProvider: config.ProviderFake}, cs, false, getenvOf(map[string]string{"PRIVACY_KEY": goodKey()}), quiet())
	if !errors.Is(err, store.ErrPrivacyStateMissing) {
		t.Fatalf("lost identity state accepted at startup: %v", err)
	}
}

func TestLocalFileCasesSelectDurablePrivacyStorage(t *testing.T) {
	cs, err := store.NewFile(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, kind, err := newPrivacyStore(cs, getenvOf(nil)); err != nil || kind != config.CasesFile {
		t.Fatalf("File cases selected %s: %v", kind, err)
	}
	if _, _, _, err := newPrivacyStore(cs, getenvOf(map[string]string{"K_SERVICE": "backend"})); err == nil {
		t.Fatal("Cloud Run accepted local File privacy state")
	}
}

func TestCloudRunNeverGetsAProcessLocalPrivacyStore(t *testing.T) {
	env := map[string]string{"PRIVACY_KEY": goodKey(), "K_SERVICE": "backend"}
	if _, err := newPrivacy(context.Background(), config.Config{LLMProvider: config.ProviderFake}, store.NewMemory(), false, getenvOf(env), quiet()); err == nil || !strings.Contains(err.Error(), "CASES_STORE=firestore") {
		t.Fatalf("Cloud Run with non-Firestore cases must not start: %v", err)
	}
	delete(env, "K_SERVICE")
	rt, err := newPrivacy(context.Background(), config.Config{LLMProvider: config.ProviderFake}, store.NewMemory(), false, getenvOf(env), quiet())
	if err != nil || rt == nil {
		t.Fatalf("a local run with an explicit key starts: %v", err)
	}
}

func TestSmokeBuildsAConstantOnlyRuntime(t *testing.T) {
	rt, err := newPrivacy(context.Background(), config.Config{}, nil, true, getenvOf(nil), quiet())
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Check(context.Background()); err == nil {
		t.Fatal("a smoke runtime is never ready for traffic")
	}
	raw := llm.FakeText(`{"origin_country":"Thailand","confidence":0.5}`)
	cfg := config.Config{EngineModel: "gemini-4-argon", MaxOutputTokens: 100, LLMTimeout: 5e9}
	model := rt.ProbeModel(rt.GuardModel(raw, "primary"), smokeRequest(cfg))
	if _, err := model.Generate(context.Background(), smokeRequest(cfg)); err != nil {
		t.Fatalf("the smoke request is the registered constant: %v", err)
	}
	if len(raw.Calls()) != 1 {
		t.Fatal("the smoke call did not reach the provider")
	}
	if _, err := rt.GuardModel(raw, "x").Generate(context.Background(), smokeRequest(cfg)); err == nil {
		t.Fatal("the guard alone must not trust the constant")
	}
}

func TestRequiredGuardsFollowTheConfiguration(t *testing.T) {
	has := func(roles []string, want ...string) bool {
		got := map[string]bool{}
		for _, r := range roles {
			got[r] = true
		}
		for _, w := range want {
			if !got[w] {
				return false
			}
		}
		return true
	}
	env := getenvOf(nil)
	base := requiredGuards(config.Config{LLMProvider: config.ProviderFake, VerifierCacheStore: config.VerdictsFile}, env)
	if !has(base, "model:primary", "cache:verdicts", "cache:engine") || has(base, "model:fallback", "model:japan") {
		t.Fatalf("%v", base)
	}
	full := requiredGuards(config.Config{LLMProvider: config.ProviderVertex, FallbackEngineModel: "m", JapanEngine: true, VerifierCacheStore: config.VerdictsFirestore, ADCVDCheck: true, ADCVDScopeReader: true},
		getenvOf(map[string]string{"JAPAN_LITELLM_API_KEY": "x"}))
	if !has(full, "model:primary", "model:fallback", "model:japan", "cache:verdicts", "cache:engine", "cache:scope-reader") {
		t.Fatalf("%v", full)
	}
	if off := requiredGuards(config.Config{LLMProvider: config.ProviderVertex, VerifierCacheStore: config.VerdictsOff}, env); has(off, "cache:engine") {
		t.Fatalf("no cache, no cache scope: %v", off)
	}
}

// The real newBase puts the guard over the raw provider: with the fake
// provider (a raw client) nothing is sent without a bound operation, with the
// metering off or on.
func TestNewBaseGuardsTheRawProviderWhetherOrNotMeteringIsOn(t *testing.T) {
	tp := newTestPrivacy(t)
	cfg := config.Config{LLMProvider: config.ProviderFake}
	base, err := newBase(context.Background(), cfg, tp.rt)
	if err != nil {
		t.Fatal(err)
	}
	for name, meter := range map[string]*spend.Meter{"metering off": nil, "metering on": spend.New(spend.NewMemory(), 100)} {
		t.Run(name, func(t *testing.T) {
			model, engine, _, err := buildModels(context.Background(), cfg, base, meter, tp.rt, quiet(), false)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range []llm.Model{model, engine} {
				_, err := m.Generate(context.Background(), llm.Request{Model: "gemini-3.8-flash", Messages: []llm.Message{{Role: llm.RoleUser, Content: "hello"}}})
				var pe *enforce.Error
				if !errors.As(err, &pe) || pe.Outcome() != "unknown_caller_classification" {
					t.Fatalf("an unbound call must be refused before the provider: %v", err)
				}
			}
			if meter != nil {
				if _, total := meter.Over(context.Background()); total != 0 {
					t.Fatalf("a refused call was charged %v", total)
				}
			}
		})
	}
	if got := strings.Join(tp.rt.Guarded(), ","); got != "model:primary" {
		t.Fatalf("guarded roles = %q", got)
	}
}

func TestBoundOperationsReachTheProviderOnlyThroughTheGuard(t *testing.T) {
	tp := newTestPrivacy(t)
	cfg := config.Config{LLMProvider: config.ProviderFake}
	raw := &llm.Fake{Respond: func(llm.Request) (llm.Response, error) { return llm.Response{Text: "{}"}, nil }}
	model, _, _, err := buildModels(context.Background(), cfg, tp.rt.GuardModel(raw, "primary"), nil, tp.rt, quiet(), false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := tp.ctx(t, "case_aaaaaaaaaaaa")
	if _, err := model.Generate(ctx, llm.Request{Model: "m", Messages: []llm.Message{{Role: llm.RoleUser, Content: "Mail ops@acme-textiles-ltd.example about the Vietnam cotton fabric."}}}); err != nil {
		t.Fatal(err)
	}
	got := raw.Calls()[0].Messages[0].Content
	if strings.Contains(got, "acme-textiles-ltd") || !strings.Contains(got, "Vietnam") {
		t.Fatalf("provider saw %q", got)
	}
}

func TestHealthChecksCoverTheModelProbeAndPrivacyReadiness(t *testing.T) {
	tp := newTestPrivacy(t)
	raw := llm.FakeText("OK")
	model := tp.rt.GuardModel(raw, "primary")
	checks := healthChecks(store.NewMemory(), model, "router-model", tp.rt)
	byName := map[string]func(context.Context) error{}
	for _, c := range checks {
		byName[c.Name] = c.Run
	}
	for _, n := range []string{"case_store", "model", "privacy"} {
		if byName[n] == nil {
			t.Fatalf("missing check %q", n)
		}
	}
	if err := byName["model"](context.Background()); err != nil {
		t.Fatalf("the constant model probe must pass the guard: %v", err)
	}
	if len(raw.Calls()) != 1 || raw.Calls()[0].Messages[0].Content != "Reply with the word OK." {
		t.Fatalf("%+v", raw.Calls())
	}
	tp.rt.Require("model:fallback")
	err := byName["privacy"](context.Background())
	var re *enforce.ReadinessError
	if !errors.As(err, &re) || !strings.Contains(re.Reason, "model:fallback") {
		t.Fatalf("an unguarded required client must fail readiness: %v", err)
	}
}

// The real authority alone is insufficient: authenticated caller bindings must
// be installed before readiness, and a caller cannot invent an access grant.
func TestMissingCallerBindingsFailReadinessAndEverySend(t *testing.T) {
	rt, err := newPrivacy(context.Background(), config.Config{LLMProvider: config.ProviderFake, VerifierCacheStore: config.VerdictsOff}, store.NewMemory(), false, getenvOf(map[string]string{"PRIVACY_KEY": goodKey()}), quiet())
	if err != nil {
		t.Fatal(err)
	}
	rt.GuardModel(llm.FakeText("x"), "primary")
	if err := rt.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "workflow:bindings") {
		t.Fatalf("readiness must report the missing authorizer wiring: %v", err)
	}
	sc := confidential.Scope{Tenant: "t1", Case: "c1", Source: "s", SourceVersion: 1, Policy: rt.PolicyRef()}
	if _, err := rt.Service().Compile(context.Background(), confidential.Principal{Tenant: "t1", Subject: "alice"}, sc, confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { return nil }); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("while pending every compile is denied: %v", err)
	}
}

// The production composition caches engine predictions only inside a scope:
// keys are HMACs, values are sealed, another case never hits, and an unbound
// call is a typed refusal, not a raw-cache lookup.
func TestServerEngineCacheIsScopedSealedAndFailsClosed(t *testing.T) {
	var calls int
	base := &llm.Fake{Respond: func(llm.Request) (llm.Response, error) {
		calls++
		return llm.Response{Text: `{"origin_country":"China","confidence":0.5}`}, nil
	}}
	deps, tp := engineEnvP(t, "", base, nil)
	run := func(caseID string) (cached bool) {
		res, err := deps.Engine.Predict(tp.ctx(t, caseID), testCase("case_"+caseID))
		if err != nil {
			t.Fatal(err)
		}
		return res.Prediction.Trace.Cached
	}
	if run("aaaaaaaaaaaa") {
		t.Fatal("first run cannot be cached")
	}
	n := calls
	if !run("aaaaaaaaaaaa") {
		// same case id, new operation: same scope, so it hits
		t.Fatal("same scope must hit")
	}
	if calls != n {
		t.Fatal("a hit must not call the model")
	}
	if run("bbbbbbbbbbbb") {
		t.Fatal("another case with identical facts must not hit")
	}
	if _, err := deps.Engine.Predict(context.Background(), testCase("case_cccccccccccc")); !errors.Is(err, enforce.ErrBlocked) {
		t.Fatalf("an unbound prediction must be refused at the cache: %v", err)
	}
	dir := filepath.Join(filepath.Dir(filepath.Clean(os.Getenv("VERIFIER_CACHE_DIR"))), "engine-cache")
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) < 2 {
		t.Fatalf("expected scoped entries on disk: %v %v", files, err)
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if !strings.HasPrefix(filepath.Base(f), "sc1_") || !strings.HasPrefix(string(b), "sv1:") || strings.Contains(string(b), "China") {
			t.Fatalf("entry %s is not a scoped sealed blob", filepath.Base(f))
		}
	}
}

// The deep health response must carry a privacy readiness check whose failure
// text is fixed and value-free.
func TestPrivacyReadinessIsInTheDeepHealthResponse(t *testing.T) {
	deps, tp := engineEnvP(t, "", llm.FakeText("{}"), nil)
	tp.rt.Require("model:primary")
	var names []string
	for _, c := range deps.Checks {
		names = append(names, c.Name)
	}
	if got := strings.Join(names, ","); got != "case_store,model,privacy" {
		t.Fatalf("checks = %s", got)
	}
	if deps.FlightKey == nil {
		t.Fatal("plan flights must be scoped in the server composition")
	}
	for _, c := range deps.Checks {
		if c.Name == "privacy" {
			if err := c.Run(context.Background()); err == nil {
				t.Fatal("not ready while the case authorizer is not wired / guards missing")
			}
		}
	}
}
