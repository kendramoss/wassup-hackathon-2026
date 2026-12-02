package httpapi

import (
	"context"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/workflow"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

type listOpCount struct {
	mu sync.Mutex
	m  map[string]int
}

func (c *listOpCount) add(k string) { c.mu.Lock(); c.m[k]++; c.mu.Unlock() }
func (c *listOpCount) reset()       { c.mu.Lock(); c.m = map[string]int{}; c.mu.Unlock() }

type listCountingKV struct {
	*txstore.MemKV
	c *listOpCount
}
type listCountingTx struct {
	txstore.Tx
	c *listOpCount
}

func (t listCountingTx) Get(col, id string) (txstore.Doc, bool, error) {
	t.c.add("tx.get:" + col)
	return t.Tx.Get(col, id)
}
func (t listCountingTx) Find(col, f string, v any) ([]txstore.Item, error) {
	t.c.add("tx.find:" + col)
	return t.Tx.Find(col, f, v)
}
func (t listCountingTx) Set(col, id string, d txstore.Doc) error {
	t.c.add("tx.set:" + col)
	return t.Tx.Set(col, id, d)
}
func (k listCountingKV) RunTx(ctx context.Context, fn func(txstore.Tx) error) error {
	k.c.add("RunTx")
	return k.MemKV.RunTx(ctx, func(tx txstore.Tx) error { return fn(listCountingTx{tx, k.c}) })
}
func (k listCountingKV) Get(ctx context.Context, col, id string) (txstore.Doc, bool, error) {
	k.c.add("get:" + col)
	return k.MemKV.Get(ctx, col, id)
}
func (k listCountingKV) Find(ctx context.Context, col, f string, v any, n int) ([]txstore.Item, error) {
	k.c.add("find:" + col)
	return k.MemKV.Find(ctx, col, f, v, n)
}
func (k listCountingKV) DeleteMany(ctx context.Context, col string, ids []string) error {
	k.c.add("delmany:" + col)
	return k.MemKV.DeleteMany(ctx, col, ids)
}

type listCountingCases struct {
	*store.Memory
	c *listOpCount
}

func (s listCountingCases) Get(ctx context.Context, id string) (store.Case, error) {
	s.c.add("cases.get")
	return s.Memory.Get(ctx, id)
}
func (s listCountingCases) PrivacyHeader(ctx context.Context, id string) (store.PrivacyHeader, error) {
	s.c.add("cases.header")
	return s.Memory.PrivacyHeader(ctx, id)
}

// #1157: a list row re-read the same privacy documents about 90 times, one
// round trip after another (4.5 s live for 24 rows).
func TestCaseListRowReadsEachPrivacyDocumentOnce(t *testing.T) {
	c := &listOpCount{m: map[string]int{}}
	hs, _, _ := teamsHarness(t, func(d *Deps) {
		d.StrictAuth, d.CaseOwnership = true, true
		d.Cases = listCountingCases{d.Cases.(*store.Memory), c}
		kv := listCountingKV{txstore.NewMemKV(), c}
		pol, _ := confidential.NewPolicy("product", 1, "processor-test", time.Minute)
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
		d.Privacy, d.PrivacyAuthority, d.FlightKey = rt, auth, rt.FlightKey
	})
	list := func() map[string]int {
		c.reset()
		if code, out := hs.doAs(t, "GET", "/v1/cases", "", user("zoe")); code != 200 {
			t.Fatalf("list %d %v", code, out)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		return maps.Clone(c.m)
	}
	for i := 0; i < 2; i++ {
		if code, out := hs.doAs(t, "POST", "/v1/cases/predict", heatGunBody(t), user("zoe")); code != 201 {
			t.Fatalf("predict %d %v", code, out)
		}
	}
	before := list()
	if code, out := hs.doAs(t, "POST", "/v1/cases/predict", heatGunBody(t), user("zoe")); code != 201 {
		t.Fatalf("predict %d %v", code, out)
	}
	after := list()
	perRow := func(k string) int { return after[k] - before[k] }
	reads := 0
	for k := range after {
		if strings.HasPrefix(k, "get:") || k == "cases.header" {
			reads += perRow(k)
		}
	}
	if perRow("RunTx") > 3 || perRow("cases.header") > 1 || reads > 12 {
		t.Fatalf("one more row costs %d transactions, %d case header reads, %d plain reads: %v", perRow("RunTx"), perRow("cases.header"), reads, after)
	}
}
