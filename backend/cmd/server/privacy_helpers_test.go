package main

import (
	"context"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/confidentialtest"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
)

// testPrivacy is an isolated runtime with an explicit test key, a
// process-local transactional store and an explicit-grant authorizer. It is
// the only way tests obtain a Runtime: there is no permissive default.
type testPrivacy struct {
	rt   *enforce.Runtime
	auth *confidentialtest.Authorizer
}

var testPrivacyKey = []byte("server-test-privacy-key-0123456789abcdef")

func newTestPrivacy(t *testing.T) *testPrivacy {
	t.Helper()
	st, err := txstore.New(txstore.NewMemKV())
	if err != nil {
		t.Fatal(err)
	}
	auth := confidentialtest.NewAuthorizer()
	rt, err := enforce.New(enforce.Config{
		Keys:  confidential.Keyring{Current: "k1", Keys: map[string][]byte{"k1": testPrivacyKey}},
		Store: st, Pinger: st, Authorizer: auth,
		Detector: confidential.NewDetector(confidential.NewNER()), Now: time.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &testPrivacy{rt: rt, auth: auth}
}

func newTestRuntime(t *testing.T) *enforce.Runtime { return newTestPrivacy(t).rt }

// ctx compiles an empty projection for caseID and returns a context bound to
// its operation, as the product workflows will.
func (p *testPrivacy) ctx(t *testing.T, caseID string) context.Context {
	t.Helper()
	pr := confidential.Principal{Tenant: "tenant-a", Subject: "alice"}
	p.auth.Grant("tenant-a", "alice", caseID, confidential.PurposeCustomerWorkflow, confidential.PurposeMaintenance)
	sc := confidential.Scope{Tenant: "tenant-a", Case: caseID, Source: "src-1", SourceVersion: 1, Policy: p.rt.PolicyRef()}
	c, err := p.rt.Service().Compile(context.Background(), pr, sc, confidential.PurposeCustomerWorkflow, func(*confidential.Projector) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	ctx, op, err := p.rt.BindCompiled(context.Background(), pr, confidential.PurposeCustomerWorkflow, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(op.End)
	return ctx
}
