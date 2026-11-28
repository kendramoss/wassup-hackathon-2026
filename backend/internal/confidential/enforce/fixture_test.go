package enforce_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/confidentialtest"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

var testKey = []byte("privacy-test-key-0123456789abcdef-0123456789")

const (
	secretName  = "Tarquin Oddleigh"
	secretEmail = "tarquin.oddleigh@relay.example.org"
	secretPhone = "+1 415 555 0134"
	otherName   = "Wendell Quillfeather"
)

// failKV fronts a MemKV with a one-shot outage; production KVs carry no hooks.
type failKV struct {
	*txstore.MemKV
	mu   sync.Mutex
	next error
}

func (k *failKV) FailOnce(err error) { k.mu.Lock(); k.next = err; k.mu.Unlock() }

func (k *failKV) take() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	e := k.next
	k.next = nil
	return e
}

func (k *failKV) RunTx(ctx context.Context, fn func(txstore.Tx) error) error {
	if err := k.take(); err != nil {
		return err
	}
	return k.MemKV.RunTx(ctx, fn)
}

type fixture struct {
	rt       *enforce.Runtime
	kv       *failKV
	store    *txstore.Store
	clock    *confidentialtest.Clock
	auth     *confidentialtest.Authorizer
	raw      *llm.Fake
	model    llm.Model // raw guarded
	lastText string    // projected text of the latest compiled fixture case
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	kv := &failKV{MemKV: txstore.NewMemKV()}
	st, err := txstore.New(kv)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{kv: kv, store: st, clock: confidentialtest.NewClock(), auth: confidentialtest.NewAuthorizer(),
		raw: &llm.Fake{Respond: func(llm.Request) (llm.Response, error) { return llm.Response{Text: "ok"}, nil }}}
	f.rt, err = enforce.New(enforce.Config{
		Keys:  confidential.Keyring{Current: "k1", Keys: map[string][]byte{"k1": testKey}},
		Store: st, Pinger: st, Authorizer: f.auth,
		Detector: confidential.NewDetector(confidential.NewNER()), Now: f.clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.model = f.rt.GuardModel(f.raw, "primary")
	return f
}

func (f *fixture) scope(tenant, caseID string, version uint64) confidential.Scope {
	return confidential.Scope{Tenant: tenant, Case: caseID, Source: "src-1", SourceVersion: version, Policy: f.rt.PolicyRef()}
}

func alice(tenant string) confidential.Principal {
	return confidential.Principal{Tenant: tenant, Subject: "alice"}
}

func (f *fixture) grant(tenant string, cases ...string) {
	for _, c := range cases {
		f.auth.Grant(tenant, "alice", c, confidential.PurposeCustomerWorkflow, confidential.PurposeMCPModel, confidential.PurposeHuman, confidential.PurposeMaintenance)
	}
}

// bind compiles a small case that makes secretName a known private person and
// binds the operation to a context.
func (f *fixture) bind(t *testing.T, tenant, caseID string) (context.Context, *enforce.Operation) {
	t.Helper()
	return f.bindAt(t, tenant, caseID, 1)
}

func (f *fixture) bindAt(t *testing.T, tenant, caseID string, version uint64) (context.Context, *enforce.Operation) {
	t.Helper()
	f.grant(tenant, caseID)
	sc := f.scope(tenant, caseID, version)
	c, err := f.rt.Service().Compile(context.Background(), alice(tenant), sc, confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error {
		p.Inventory().Add(confidential.ClassPerson, secretName)
		_, err := p.Text(confidential.FieldFree, "Contact "+secretName+" about the cotton fabric from Vietnam.")
		return err
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	ctx, op, err := f.rt.BindCompiled(context.Background(), alice(tenant), confidential.PurposeCustomerWorkflow, c)
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	t.Cleanup(op.End)
	return ctx, op
}

func (f *fixture) lastCall(t *testing.T) llm.Request {
	t.Helper()
	calls := f.raw.Calls()
	if len(calls) == 0 {
		t.Fatal("the provider was never called")
	}
	return calls[len(calls)-1]
}

// wire renders everything a provider would see of a request, including media
// bytes json omits.
func wire(r llm.Request) string {
	b, _ := json.Marshal(r)
	var sb strings.Builder
	sb.Write(b)
	for _, m := range r.Messages {
		for _, p := range m.Parts {
			sb.Write(p.Data)
		}
	}
	return sb.String()
}

func mustNotContain(t *testing.T, where, text string, banned ...string) {
	t.Helper()
	low := strings.ToLower(text)
	for _, b := range banned {
		if strings.Contains(low, strings.ToLower(b)) {
			t.Fatalf("%s leaked %q", where, b)
		}
	}
}

var _ = time.Second
