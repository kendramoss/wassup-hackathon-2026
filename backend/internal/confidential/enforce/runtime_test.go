package enforce_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func b64(n int, fill byte) string {
	return base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(fill), n)))
}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

type fakeSecrets struct {
	payload []byte
	err     error
	asked   *string
}

func (f fakeSecrets) Access(_ context.Context, res string) ([]byte, error) {
	if f.asked != nil {
		*f.asked = res
	}
	return f.payload, f.err
}

func TestKeyResolutionOrderAndRotationRing(t *testing.T) {
	ctx := context.Background()
	kr, err := enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEY": b64(32, 'a')})}.ResolveKeyring(ctx)
	if err != nil || len(kr.Keys) != 1 || len(kr.Keys[kr.Current]) != 32 {
		t.Fatalf("%v %v", kr.Current, err)
	}
	ring, _ := json.Marshal(map[string]any{"current": "k2", "keys": map[string]string{"k1": b64(32, 'a'), "k2": b64(40, 'b')}})
	kr, err = enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEYRING": string(ring), "PRIVACY_KEY": b64(32, 'z')})}.ResolveKeyring(ctx)
	if err != nil || kr.Current != "k2" || len(kr.Keys) != 2 {
		t.Fatalf("a keyring takes precedence: %v", err)
	}
}

// A bare key's id is derived from the key itself, so replacing the value can
// never reuse an id for different material: records sealed under the old key
// report an unloaded key instead of failing to open under a same-named key.
func TestABareKeysIdIsItsFingerprintAndOverwritingItCannotReuseAnID(t *testing.T) {
	ctx := context.Background()
	one, err := enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEY": b64(32, 'a')})}.ResolveKeyring(ctx)
	if err != nil {
		t.Fatal(err)
	}
	two, err := enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEY": b64(32, 'b')})}.ResolveKeyring(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if one.Current == two.Current || strings.Contains(one.Current, "aaaa") {
		t.Fatalf("different key material must have different ids: %q %q", one.Current, two.Current)
	}
	again, _ := enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEY": b64(32, 'a')})}.ResolveKeyring(ctx)
	if again.Current != one.Current {
		t.Fatal("the id must be stable for the same key")
	}
	// the same holds for a bare key read from Secret Manager
	sm, err := enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEY_SECRET": "projects/p/secrets/s/versions/latest"}), Secrets: fakeSecrets{payload: []byte(b64(32, 'a'))}}.ResolveKeyring(ctx)
	if err != nil || sm.Current != one.Current {
		t.Fatalf("%v %q", err, sm.Current)
	}
	// an explicit id for a bare key is ambiguous and refused: rotation is a keyring
	if _, err := (enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEY": b64(32, 'a'), "PRIVACY_KEY_ID": "k1"})}).ResolveKeyring(ctx); !errors.Is(err, enforce.ErrBadKey) {
		t.Fatalf("PRIVACY_KEY_ID with a bare key must be refused: %v", err)
	}
}

func TestKeyringsRejectAmbiguousIDsAndReusedMaterial(t *testing.T) {
	ctx := context.Background()
	dup := `{"current":"k1","keys":{"k1":"` + b64(32, 'a') + `","k1":"` + b64(32, 'b') + `"}}`
	if _, err := (enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEYRING": dup})}).ResolveKeyring(ctx); !errors.Is(err, enforce.ErrBadKey) {
		t.Fatalf("a duplicated id must be refused, not resolved to the last value: %v", err)
	}
	same := `{"current":"k2","keys":{"k1":"` + b64(32, 'a') + `","k2":"` + b64(32, 'a') + `"}}`
	if _, err := (enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEYRING": same})}).ResolveKeyring(ctx); !errors.Is(err, enforce.ErrBadKey) {
		t.Fatalf("a new id over the same key material is not a rotation: %v", err)
	}
	ok := `{"current":"k2","keys":{"k1":"` + b64(32, 'a') + `","k2":"` + b64(32, 'b') + `"}}`
	if kr, err := (enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEYRING": ok})}).ResolveKeyring(ctx); err != nil || kr.Current != "k2" || len(kr.Keys) != 2 {
		t.Fatalf("%v", err)
	}
}

func TestMissingOrWeakKeysAreNeverReplacedByAFallback(t *testing.T) {
	ctx := context.Background()
	if _, err := (enforce.KeySource{Getenv: env(nil)}).ResolveKeyring(ctx); !errors.Is(err, enforce.ErrNotProvisioned) {
		t.Fatalf("nothing set: %v", err)
	}
	for name, e := range map[string]map[string]string{
		"short key":  {"PRIVACY_KEY": b64(16, 'a')},
		"not base64": {"PRIVACY_KEY": "!!!not-base64!!!"},
		"bad ring":   {"PRIVACY_KEYRING": `{"current":"x","keys":{"y":"` + b64(32, 'a') + `"}}`},
		"bad json":   {"PRIVACY_KEYRING": `{nope`},
		"bad key id": {"PRIVACY_KEY": b64(32, 'a'), "PRIVACY_KEY_ID": "bad id!"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := enforce.KeySource{Getenv: env(e)}.ResolveKeyring(ctx)
			if !errors.Is(err, enforce.ErrBadKey) {
				t.Fatalf("want ErrBadKey, got %v", err)
			}
			if strings.Contains(err.Error(), "aaaa") {
				t.Fatal("error carries key material")
			}
		})
	}
}

func TestSecretManagerConventionSurvivesAReplacedEnvironment(t *testing.T) {
	ctx := context.Background()
	var asked string
	payload := []byte(b64(32, 'q'))
	// the deploy command leaves only the Cloud Run variables and the project
	e := env(map[string]string{"K_SERVICE": "backend", "GOOGLE_CLOUD_PROJECT": "demo-project"})
	kr, err := enforce.KeySource{Getenv: e, Secrets: fakeSecrets{payload: payload, asked: &asked}}.ResolveKeyring(ctx)
	if err != nil || len(kr.Keys[kr.Current]) != 32 {
		t.Fatalf("%v", err)
	}
	if asked != "projects/demo-project/secrets/origin-proof-privacy-key/versions/latest" {
		t.Fatalf("convention resource = %q", asked)
	}
	// outside Cloud Run the convention is not guessed
	if _, err := (enforce.KeySource{Getenv: env(map[string]string{"GOOGLE_CLOUD_PROJECT": "demo-project"}), Secrets: fakeSecrets{payload: payload}}).ResolveKeyring(ctx); !errors.Is(err, enforce.ErrNotProvisioned) {
		t.Fatalf("local runs need an explicit source: %v", err)
	}
	// an unreadable secret is "not provisioned", never a fallback
	if _, err := (enforce.KeySource{Getenv: e, Secrets: fakeSecrets{err: errors.New("permission denied for projects/demo-project")}}).ResolveKeyring(ctx); !errors.Is(err, enforce.ErrNotProvisioned) || strings.Contains(err.Error(), "demo-project") {
		t.Fatalf("%v", err)
	}
	// malformed explicit references are refused
	if _, err := (enforce.KeySource{Getenv: env(map[string]string{"PRIVACY_KEY_SECRET": "https://evil.example/x"}), Secrets: fakeSecrets{payload: payload}}).ResolveKeyring(ctx); !errors.Is(err, enforce.ErrBadKey) {
		t.Fatalf("%v", err)
	}
	// ring JSON stored in the secret
	ring, _ := json.Marshal(map[string]any{"current": "k3", "keys": map[string]string{"k3": b64(32, 'r')}})
	if kr, err := (enforce.KeySource{Getenv: e, Secrets: fakeSecrets{payload: ring}}).ResolveKeyring(ctx); err != nil || kr.Current != "k3" {
		t.Fatalf("%v", err)
	}
}

func TestSecretManagerReaderUsesTheAccessEndpoint(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewEncoder(w).Encode(map[string]any{"payload": map[string]string{"data": base64.StdEncoding.EncodeToString([]byte("hello"))}})
	}))
	defer srv.Close()
	m := &enforce.SecretManager{Client: srv.Client(), BaseURL: srv.URL}
	got, err := m.Access(context.Background(), "projects/p/secrets/s/versions/latest")
	if err != nil || string(got) != "hello" || path != "/projects/p/secrets/s/versions/latest:access" {
		t.Fatalf("%q %q %v", got, path, err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope secret-detail", http.StatusForbidden)
	}))
	defer bad.Close()
	m = &enforce.SecretManager{Client: bad.Client(), BaseURL: bad.URL}
	if _, err := m.Access(context.Background(), "projects/p/secrets/s/versions/latest"); !errors.Is(err, enforce.ErrNotProvisioned) || strings.Contains(err.Error(), "secret-detail") {
		t.Fatalf("%v", err)
	}
}

func TestNewRefusesMissingPieces(t *testing.T) {
	f := newFixture(t)
	good := enforce.Config{Keys: confidential.Keyring{Current: "k1", Keys: map[string][]byte{"k1": testKey}}, Store: f.store, Pinger: f.store,
		Authorizer: f.auth, Detector: confidential.NewDetector(confidential.NewNER()), Now: f.clock.Now}
	if _, err := enforce.New(good); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*enforce.Config){
		"key":        func(c *enforce.Config) { c.Keys = confidential.Keyring{} },
		"short key":  func(c *enforce.Config) { c.Keys.Keys = map[string][]byte{"k1": []byte("short")} },
		"store":      func(c *enforce.Config) { c.Store = nil },
		"pinger":     func(c *enforce.Config) { c.Pinger = nil },
		"authorizer": func(c *enforce.Config) { c.Authorizer = nil },
		"detector":   func(c *enforce.Config) { c.Detector = nil },
		"patterns only": func(c *enforce.Config) {
			c.Detector = confidential.NewDetector(nil)
		},
		"clock": func(c *enforce.Config) { c.Now = nil },
	} {
		t.Run(name, func(t *testing.T) {
			c := good
			mut(&c)
			if _, err := enforce.New(c); err == nil {
				t.Fatal("must be refused")
			}
		})
	}
}

func TestReadinessCoversStoreAuthorizerGuardsAndCaches(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if err := f.rt.Check(ctx); err != nil {
		t.Fatalf("fully wired: %v", err)
	}
	f.rt.Require("model:primary", "model:fallback", "cache:engine")
	err := f.rt.Check(ctx)
	var re *enforce.ReadinessError
	if !errors.As(err, &re) || !strings.Contains(re.PublicMessage(), "model:fallback") || !strings.Contains(re.PublicMessage(), "cache:engine") {
		t.Fatalf("missing guards must fail readiness: %v", err)
	}
	f.rt.GuardModel(llm.FakeText("x"), "fallback")
	f.rt.ScopedBlobs(newMemBlobs(), "engine")
	if err := f.rt.Check(ctx); err != nil {
		t.Fatalf("all required roles guarded: %v", err)
	}
}

func TestReadinessFailsWhileTheAuthorizerIsPendingOrTheStoreIsDown(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	rt, err := enforce.New(enforce.Config{Keys: confidential.Keyring{Current: "k1", Keys: map[string][]byte{"k1": testKey}}, Store: f.store, Pinger: f.store,
		Authorizer: enforce.PendingAuthorizer{}, Detector: confidential.NewDetector(confidential.NewNER()), Now: f.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Check(ctx); err == nil || !strings.Contains(err.Error(), "not wired") {
		t.Fatalf("a pending authorizer must fail readiness: %v", err)
	}
	// and every customer send is refused while pending
	if _, _, err := rt.BindContext(ctx, alice("t1"), confidential.ContextRef{Scope: confidential.Scope{Tenant: "t1", Case: "c1", Source: "s", SourceVersion: 1, Policy: rt.PolicyRef()}}, confidential.PurposeCustomerWorkflow); err == nil {
		t.Fatal("pending authorizer must deny")
	}
	f2 := newFixture(t)
	f2.kv.FailOnce(errors.New("permission denied"))
	if err := f2.rt.Check(ctx); err == nil {
		t.Fatal("a store that cannot write must fail readiness")
	}
}

func TestConstantOnlyRuntimeSendsProbesAndNothingElse(t *testing.T) {
	rt := enforce.NewConstantOnly(time.Now)
	raw := llm.FakeText("ok")
	m := rt.GuardModel(raw, "smoke")
	probe := llm.Request{Model: "m", Messages: []llm.Message{{Role: llm.RoleUser, Content: "constant"}}}
	if _, err := rt.ProbeModel(m, probe).Generate(context.Background(), probe); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Generate(context.Background(), probe); err == nil {
		t.Fatal("without the probe wrapper nothing is trusted")
	}
	if err := rt.Check(context.Background()); err == nil {
		t.Fatal("a constant-only runtime is never ready for traffic")
	}
	if _, _, err := rt.BindContext(context.Background(), alice("t"), confidential.ContextRef{}, confidential.PurposeCustomerWorkflow); err == nil {
		t.Fatal("no customer operation without a service")
	}
	ctx := rt.BindPublic(context.Background())
	if _, err := m.Generate(ctx, probe); err == nil {
		t.Fatal("a public query needs the detector; the constant-only runtime has none")
	}
}

// The provider's wire payload, captured by an HTTP recorder in front of the
// REAL LiteLLM adapter (offline; no model is involved).
func TestTheProvidersWirePayloadCarriesTokensNotValues(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   "m",
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "fine"}, "finish_reason": "stop"}},
		})
	}))
	defer srv.Close()
	f := newFixture(t)
	model := f.rt.GuardModel(llm.NewLiteLLM(srv.URL, "unit-test-key", 5*time.Second), "gateway")
	ctx, _ := f.bind(t, "t1", "c1")
	req := llm.Request{Model: "m", System: "Analyst for " + secretName, Messages: []llm.Message{{Role: llm.RoleUser, Content: "Mail " + secretEmail + " or call " + secretPhone + "; fabric from Vietnam."}}}
	if _, err := model.Generate(ctx, req); err != nil {
		t.Fatal(err)
	}
	if len(body) == 0 {
		t.Fatal("nothing reached the recorder")
	}
	mustNotContain(t, "HTTP body", string(body), secretName, secretEmail, "555 0134", "unit-test-key")
	if !strings.Contains(string(body), "Vietnam") || !confidential.TokenPattern.Match(body) {
		t.Fatalf("tokens in, facts kept: %s", body)
	}
	body = nil
	if _, err := model.Generate(context.Background(), req); err == nil || len(body) != 0 {
		t.Fatal("without an operation nothing may reach the wire")
	}
}
