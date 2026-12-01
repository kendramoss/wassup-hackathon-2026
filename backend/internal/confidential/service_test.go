package confidential_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/confidentialtest"
)

var (
	keyA = []byte("0123456789abcdef0123456789abcdef-A")
	keyB = []byte("fedcba9876543210fedcba9876543210-B")
)

type env struct {
	svc   *confidential.Service
	store *confidentialtest.MemStore
	clock *confidentialtest.Clock
	auth  *confidentialtest.Authorizer
	pol   *confidential.Policies
	cfg   confidential.Config
}

func newEnv(t *testing.T) *env {
	t.Helper()
	p1, err := confidential.NewPolicy("default", 1, "configured_processor", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	pol, err := confidential.NewPolicies(p1)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{store: confidentialtest.NewMemStore(), clock: confidentialtest.NewClock(), auth: confidentialtest.NewAuthorizer(), pol: pol}
	e.cfg = confidential.Config{
		Keys:       confidential.Keyring{Current: "k1", Keys: map[string][]byte{"k1": keyA}},
		Store:      e.store,
		Authorizer: e.auth,
		Policies:   pol,
		Detector:   confidential.NewDetector(confidential.NewNER()),
		Now:        e.clock.Now,
	}
	e.svc, err = confidential.NewService(e.cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func alice(tenant string) confidential.Principal {
	return confidential.Principal{Tenant: tenant, Subject: "alice"}
}

func scope(tenant, caseID string, ver uint64) confidential.Scope {
	return confidential.Scope{Tenant: tenant, Case: caseID, Source: "src-1", SourceVersion: ver, Policy: confidential.PolicyRef{ID: "default", Version: 1}}
}

const note = "Ask Tarquin Oddleigh at tarquin.oddleigh@relay.example.org about the fabric from Vietnam."

func compileNote(t *testing.T, e *env, p confidential.Principal, sc confidential.Scope) (confidential.Compiled, string) {
	t.Helper()
	var out string
	res, err := e.svc.Compile(context.Background(), p, sc, confidential.PurposeCustomerWorkflow, func(pr *confidential.Projector) error {
		pr.Inventory().Add(confidential.ClassPerson, "Tarquin Oddleigh")
		var err error
		out, err = pr.Text(confidential.FieldFree, note)
		return err
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return res, out
}

func grantAll(e *env, tenant string, caseIDs ...string) {
	for _, c := range caseIDs {
		e.auth.Grant(tenant, "alice", c, confidential.PurposeCustomerWorkflow, confidential.PurposeMCPModel, confidential.PurposeHuman, confidential.PurposeMaintenance)
	}
}

func TestCompileRemovesPIIKeepsCountryAndIsStable(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	_, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	for _, leak := range []string{"Tarquin", "Oddleigh", "tarquin.oddleigh", "relay.example"} {
		if strings.Contains(out, leak) {
			t.Fatalf("output leaks %q: %s", leak, out)
		}
	}
	if !strings.Contains(out, "fabric from Vietnam.") {
		t.Fatalf("legal country was lost: %s", out)
	}
	_, again := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	if again != out {
		t.Fatalf("a second compile of the same case version must reuse tokens:\n%s\n%s", out, again)
	}
}

func TestConcurrentCompilesShareOneVocabulary(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	var wg sync.WaitGroup
	outs := make([]string, 24)
	for i := range outs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var out string
			_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(pr *confidential.Projector) error {
				var err error
				out, err = pr.Text(confidential.FieldFree, fmt.Sprintf("%s Also reach Person%d Marlowe at m%d.person@relay.example.org.", note, i%3, i%3))
				return err
			})
			if err != nil {
				t.Error(err)
			}
			outs[i] = out
		}(i)
	}
	wg.Wait()
	by := map[string]string{}
	for i, o := range outs {
		k := fmt.Sprint(i % 3)
		if prev, ok := by[k]; ok && prev != o {
			t.Fatalf("concurrent votes saw different token maps:\n%s\n%s", prev, o)
		}
		by[k] = o
	}
	recs, _ := e.store.ListCase(context.Background(), "t1", "c1")
	if len(recs) != 1 {
		t.Fatalf("one case version must have one context record, got %d", len(recs))
	}
}

func TestLeaseExpiryDoesNotEraseCaseVersionContext(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	if _, _, err := e.svc.OpenLease(context.Background(), alice("t1"), res.Lease.ID); err != nil {
		t.Fatalf("fresh lease: %v", err)
	}
	e.clock.Advance(2 * time.Minute)
	if _, _, err := e.svc.OpenLease(context.Background(), alice("t1"), res.Lease.ID); !errors.Is(err, confidential.ErrLeaseExpired) {
		t.Fatalf("want ErrLeaseExpired, got %v", err)
	}
	back, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out)
	if err != nil || !strings.Contains(back, "Tarquin Oddleigh") {
		t.Fatalf("saved-case restoration must outlive the lease: %q %v", back, err)
	}
	_, out2 := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	if out2 != out {
		t.Fatal("tokens must be stable across operation leases")
	}
}

func TestLeaseViewIsFrozenWhileContextGrows(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, _ := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(pr *confidential.Projector) error {
		_, err := pr.Text(confidential.FieldFree, "also Wilhelmina Strangeways at ws.person@relay.example.org")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_, view, err := e.svc.OpenLease(context.Background(), alice("t1"), res.Lease.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Len() != res.View.Len() {
		t.Fatalf("a lease must keep the map it was granted: %d vs %d", view.Len(), res.View.Len())
	}
}

func TestCrossTenantAccessDenied(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	grantAll(e, "t2", "c1")
	res, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	if _, _, err := e.svc.OpenLease(context.Background(), alice("t2"), res.Lease.ID); !errors.Is(err, confidential.ErrNotFound) {
		t.Fatalf("another tenant must not open the lease, got %v", err)
	}
	if _, err := e.svc.RestoreText(context.Background(), alice("t2"), scope("t1", "c1", 1), confidential.PurposeHuman, out); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("scope for another tenant must be denied, got %v", err)
	}
	_, other := compileNote(t, e, alice("t2"), scope("t2", "c1", 1))
	if other == out {
		t.Fatal("tenants with the same case id must have unrelated tokens")
	}
	if _, err := e.svc.RestoreText(context.Background(), alice("t2"), scope("t2", "c1", 1), confidential.PurposeHuman, out); !errors.Is(err, confidential.ErrUnknownToken) {
		t.Fatalf("a token from another tenant must be unknown, got %v", err)
	}
}

func TestAuthorizerIsRequiredPerPurposeAndCase(t *testing.T) {
	e := newEnv(t)
	e.auth.Grant("t1", "alice", "c1", confidential.PurposeCustomerWorkflow)
	var ran bool
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c2", 1), confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { ran = true; return nil })
	if !errors.Is(err, confidential.ErrDenied) || ran {
		t.Fatalf("ungranted case must be denied before any work: %v ran=%v", err, ran)
	}
	if _, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, "x"); !errors.Is(err, confidential.ErrDenied) {
		t.Fatalf("human purpose was never granted: %v", err)
	}
	if recs, _ := e.store.ListCase(context.Background(), "t1", "c2"); len(recs) != 0 {
		t.Fatal("a denied compile wrote state")
	}
}

func TestRestorationIsHumanOnly(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	_, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	for _, p := range []confidential.Purpose{confidential.PurposeCustomerWorkflow, confidential.PurposeMCPModel, confidential.PurposePublicQuery, confidential.PurposeConstantProbe, "bogus"} {
		if _, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), p, out); !errors.Is(err, confidential.ErrRestorationDenied) {
			t.Fatalf("purpose %q must never restore: %v", p, err)
		}
	}
}

func TestModelAudienceCannotCompileForPublicOrProbePurpose(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	for _, p := range []confidential.Purpose{confidential.PurposeHuman, confidential.PurposePublicQuery, confidential.PurposeConstantProbe, ""} {
		_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), p, func(*confidential.Projector) error { return nil })
		if !errors.Is(err, confidential.ErrDenied) {
			t.Fatalf("purpose %q must not compile a model projection: %v", p, err)
		}
	}
}

func TestForgedTokensAreDetected(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	if err := res.View.CheckTokens(out); err != nil {
		t.Fatalf("own tokens must pass: %v", err)
	}
	forged := out + " also [PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]"
	if err := res.View.CheckTokens(forged); !errors.Is(err, confidential.ErrUnknownToken) {
		t.Fatalf("forged token must be rejected: %v", err)
	}
	if _, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, forged); !errors.Is(err, confidential.ErrUnknownToken) {
		t.Fatalf("restoring a forged token must fail closed: %v", err)
	}
}

func TestSourceEditCreatesNewContextAndStalesOldLeases(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	r1, out1 := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	r2, out2 := compileNote(t, e, alice("t1"), scope("t1", "c1", 2))
	if out1 == out2 {
		t.Fatal("a new source version must not share tokens with the old one")
	}
	if _, _, err := e.svc.OpenLease(context.Background(), alice("t1"), r1.Lease.ID); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("a lease for a superseded source version must be stale: %v", err)
	}
	if _, _, err := e.svc.OpenLease(context.Background(), alice("t1"), r2.Lease.ID); err != nil {
		t.Fatal(err)
	}
	back, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out1)
	if err != nil || !strings.Contains(back, "Tarquin Oddleigh") {
		t.Fatalf("history must still restore: %q %v", back, err)
	}
	if _, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { return nil }); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("compiling an old source version must be stale: %v", err)
	}
	if _, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out2); !errors.Is(err, confidential.ErrUnknownToken) {
		t.Fatalf("version 2 tokens must not resolve in version 1: %v", err)
	}
}

func TestPolicyChangeInvalidatesPendingLeasesAndCompiles(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, _ := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	p2, _ := confidential.NewPolicy("default", 2, "configured_processor", time.Minute)
	if err := e.pol.Publish(p2); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.OpenLease(context.Background(), alice("t1"), res.Lease.ID); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("lease under a replaced policy must be stale: %v", err)
	}
	if _, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { return nil }); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("compile under the old policy version must be stale: %v", err)
	}
	if err := e.pol.Publish(p2); err == nil {
		t.Fatal("a policy version must not be republished or lowered")
	}
	sc := scope("t1", "c1", 1)
	sc.Policy.Version = 2
	if _, err := e.svc.Compile(context.Background(), alice("t1"), sc, confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { return nil }); err != nil {
		t.Fatalf("new policy: %v", err)
	}
	sc.Policy.ID = "unregistered"
	if _, err := e.svc.Compile(context.Background(), alice("t1"), sc, confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { return nil }); !errors.Is(err, confidential.ErrUntrustedPolicy) {
		t.Fatalf("unknown policy must be untrusted: %v", err)
	}
}

func TestDeleteCaseRemovesMapsAndBlocksResurrection(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	res, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	if err := e.svc.DeleteCase(context.Background(), alice("t1"), "t1", "c1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.OpenLease(context.Background(), alice("t1"), res.Lease.ID); !errors.Is(err, confidential.ErrNotFound) && !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("lease after delete: %v", err)
	}
	if _, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("restore after delete must be stale: %v", err)
	}
	if _, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(pr *confidential.Projector) error {
		_, err := pr.Text(confidential.FieldFree, note)
		return err
	}); !errors.Is(err, confidential.ErrStale) {
		t.Fatalf("a late output must not resurrect a deleted case: %v", err)
	}
	if recs, _ := e.store.ListCase(context.Background(), "t1", "c1"); len(recs) != 0 {
		t.Fatal("deleted case left a context behind")
	}
	if e.store.Leases() != 0 {
		t.Fatal("deleted case left a lease behind")
	}
}

func TestStoredStateHoldsNoPlaintext(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	dump := e.store.Dump()
	for _, leak := range []string{"Tarquin", "Oddleigh", "relay.example", "Vietnam"} {
		if strings.Contains(dump, leak) {
			t.Fatalf("store holds %q in the clear", leak)
		}
	}
}

func TestSealedRecordIsBoundToItsScope(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1", "c2")
	_, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	rec, err := e.store.GetContext(context.Background(), scope("t1", "c1", 1))
	if err != nil {
		t.Fatal(err)
	}
	moved := rec
	moved.Scope = scope("t1", "c2", 1)
	moved.Revision = 1
	if err := e.store.PutContext(context.Background(), moved, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c2", 1), confidential.PurposeHuman, out); !errors.Is(err, confidential.ErrInvalidKey) {
		t.Fatalf("a sealed map copied to another case must not open: %v", err)
	}
}

func TestKeyRotationReSealsAndRetiresOldKey(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	_, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))

	rotating := e.cfg
	rotating.Keys = confidential.Keyring{Current: "k2", Keys: map[string][]byte{"k1": keyA, "k2": keyB}}
	both, err := confidential.NewService(rotating)
	if err != nil {
		t.Fatal(err)
	}
	if back, err := both.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out); err != nil || !strings.Contains(back, "Tarquin") {
		t.Fatalf("old record must open while both keys are loaded: %v", err)
	}
	if err := both.Reseal(context.Background(), alice("t1"), "t1", "c1"); err != nil {
		t.Fatal(err)
	}
	retired := e.cfg
	retired.Keys = confidential.Keyring{Current: "k2", Keys: map[string][]byte{"k2": keyB}}
	only, _ := confidential.NewService(retired)
	if back, err := only.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out); err != nil || !strings.Contains(back, "Tarquin") {
		t.Fatalf("re-sealed record must open with the new key alone: %v", err)
	}
	if _, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out); !errors.Is(err, confidential.ErrInvalidKey) {
		t.Fatalf("the retired key must no longer open it: %v", err)
	}
}

func TestNewServiceRefusesMissingOrWeakDependencies(t *testing.T) {
	e := newEnv(t)
	for name, mut := range map[string]func(*confidential.Config){
		"no store":      func(c *confidential.Config) { c.Store = nil },
		"no authorizer": func(c *confidential.Config) { c.Authorizer = nil },
		"no policies":   func(c *confidential.Config) { c.Policies = nil },
		"no detector":   func(c *confidential.Config) { c.Detector = nil },
		"no clock":      func(c *confidential.Config) { c.Now = nil },
		"no keys":       func(c *confidential.Config) { c.Keys = confidential.Keyring{} },
		"short key": func(c *confidential.Config) {
			c.Keys = confidential.Keyring{Current: "k", Keys: map[string][]byte{"k": []byte("short")}}
		},
		"current absent": func(c *confidential.Config) {
			c.Keys = confidential.Keyring{Current: "zz", Keys: map[string][]byte{"k1": keyA}}
		},
	} {
		cfg := e.cfg
		mut(&cfg)
		if _, err := confidential.NewService(cfg); err == nil {
			t.Errorf("%s: NewService must refuse", name)
		}
	}
}

func TestErrorsNeverCarryInputValues(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(pr *confidential.Projector) error {
		pr.Inventory().Add(confidential.ClassPlantName, "Vietnam")
		_, err := pr.Text(confidential.FieldFree, "secret Tarquin Oddleigh made in Vietnam")
		return err
	})
	if !errors.Is(err, confidential.ErrAmbiguousEntity) {
		t.Fatalf("want ambiguity, got %v", err)
	}
	if strings.Contains(err.Error(), "Tarquin") || strings.Contains(err.Error(), "Vietnam") {
		t.Fatalf("error leaks input: %v", err)
	}
	if confidential.Outcome(err) != "sanitization_failed" {
		t.Fatalf("outcome = %q", confidential.Outcome(err))
	}
}

func TestOutcomeNamesMatchTheFrozenProtocol(t *testing.T) {
	for err, want := range map[error]string{
		confidential.ErrUnknownToken:     "unknown_or_forged_token",
		confidential.ErrStale:            "stale_or_deleted_context",
		confidential.ErrNotFound:         "stale_or_deleted_context",
		confidential.ErrLeaseExpired:     "stale_or_deleted_context",
		confidential.ErrInvalidKey:       "invalid_policy_or_key",
		confidential.ErrUntrustedPolicy:  "invalid_policy_or_key",
		confidential.ErrDenied:           "unknown_caller_classification",
		confidential.ErrStoreUnavailable: "privacy_service_unavailable",
	} {
		if got := confidential.Outcome(fmt.Errorf("wrapped: %w", err)); got != want {
			t.Errorf("%v: got %q want %q", err, got, want)
		}
	}
}

// conflictStore makes the first PutContext lose a race against a competing
// compile that adds a different value.
type conflictStore struct {
	*confidentialtest.MemStore
	once   sync.Once
	before func()
}

func (c *conflictStore) PutContext(ctx context.Context, rec confidential.Record, expect uint64) error {
	c.once.Do(func() { c.before() })
	return c.MemStore.PutContext(ctx, rec, expect)
}

func TestCompileRetriesAfterLosingARaceAndAdoptsTheWinnersTokens(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	cs := &conflictStore{MemStore: e.store}
	cfg := e.cfg
	cfg.Store = cs
	svc, _ := confidential.NewService(cfg)
	cs.before = func() {
		_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
			_, err := p.Text(confidential.FieldFree, "Tarquin Oddleigh and Wilhelmina Strangeways at ws.person@relay.example.org")
			return err
		})
		if err != nil {
			t.Error(err)
		}
	}
	calls := 0
	var out string
	res, err := svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		calls++
		var err error
		out, err = p.Text(confidential.FieldFree, "ask tarquin.oddleigh@relay.example.org")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("build should run again after a lost race, ran %d times", calls)
	}
	if err := res.View.CheckTokens(out); err != nil || res.View.Len() < 2 {
		t.Fatalf("the output must use committed tokens only: %v len=%d", err, res.View.Len())
	}
	back, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out)
	if err != nil || back != "ask tarquin.oddleigh@relay.example.org" {
		t.Fatalf("%q %v", back, err)
	}
}

func TestStoreOutageIsReportedAsUnavailableNotRaw(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	e.store.FailNext(errors.New("db down: host=secret"))
	_, err := e.svc.Compile(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { return nil })
	if confidential.Outcome(err) != "privacy_service_unavailable" {
		t.Fatalf("outcome %q err %v", confidential.Outcome(err), err)
	}
}

func TestSweepLeasesLeavesContexts(t *testing.T) {
	e := newEnv(t)
	grantAll(e, "t1", "c1")
	_, out := compileNote(t, e, alice("t1"), scope("t1", "c1", 1))
	e.clock.Advance(time.Hour)
	n, err := e.svc.SweepLeases(context.Background())
	if err != nil || n != 1 || e.store.Leases() != 0 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	if _, err := e.svc.RestoreText(context.Background(), alice("t1"), scope("t1", "c1", 1), confidential.PurposeHuman, out); err != nil {
		t.Fatalf("context must survive the sweep: %v", err)
	}
}
