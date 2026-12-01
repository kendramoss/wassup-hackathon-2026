package enforce_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/adcvd"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/blob"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

type memBlobs struct{ m map[string][]byte }

func newMemBlobs() *memBlobs { return &memBlobs{m: map[string][]byte{}} }
func (b *memBlobs) Get(_ context.Context, k string) ([]byte, bool, error) {
	v, ok := b.m[k]
	return v, ok, nil
}
func (b *memBlobs) Put(_ context.Context, k string, v []byte) error { b.m[k] = v; return nil }

var _ blob.Store = (*memBlobs)(nil)

func TestScopedBlobsRoundTripWithinAScope(t *testing.T) {
	f := newFixture(t)
	inner := newMemBlobs()
	cache := f.rt.ScopedBlobs(inner, "engine")
	ctx, _ := f.bind(t, "t1", "c1")
	if err := cache.Put(ctx, "prediction-abc123", []byte(`{"origin":"Vietnam"}`)); err != nil {
		t.Fatal(err)
	}
	got, ok, err := cache.Get(ctx, "prediction-abc123")
	if err != nil || !ok || string(got) != `{"origin":"Vietnam"}` {
		t.Fatalf("%q %v %v", got, ok, err)
	}
	for k, v := range inner.m {
		if strings.Contains(k, "prediction") || strings.Contains(k, "abc123") {
			t.Fatalf("the caller's key reached storage: %s", k)
		}
		if strings.Contains(string(v), "Vietnam") || strings.Contains(string(v), "origin") {
			t.Fatalf("the value is stored in the clear: %s", v)
		}
	}
}

func TestScopedBlobsIsolateTenantCaseVersionPolicyAndStore(t *testing.T) {
	f := newFixture(t)
	inner := newMemBlobs()
	cache := f.rt.ScopedBlobs(inner, "engine")
	other := f.rt.ScopedBlobs(inner, "verdicts")
	ctx, _ := f.bind(t, "t1", "c1")
	if err := cache.Put(ctx, "k", []byte("v")); err != nil {
		t.Fatal(err)
	}
	probe := func(name string, c context.Context, cc blob.Store) {
		t.Helper()
		if _, ok, _ := cc.Get(c, "k"); ok {
			t.Fatalf("%s read another scope's entry", name)
		}
	}
	c2, _ := f.bind(t, "t1", "c2")
	probe("another case", c2, cache)
	c3, _ := f.bind(t, "t2", "c1")
	probe("another tenant", c3, cache)
	probe("another store name", ctx, other)
	f.auth.RegisterSource("t1", "c1", "src-1", 2)
	c4, _ := f.bindAt(t, "t1", "c1", 2)
	probe("another source version", c4, cache)
}

func TestScopedBlobsNeverServeAnOldRawEntry(t *testing.T) {
	f := newFixture(t)
	inner := newMemBlobs()
	inner.m["prediction-abc123"] = []byte(`{"origin":"RAW LEGACY, tenant unknown"}`)
	cache := f.rt.ScopedBlobs(inner, "engine")
	ctx, _ := f.bind(t, "t1", "c1")
	if _, ok, err := cache.Get(ctx, "prediction-abc123"); ok || err != nil {
		t.Fatalf("a legacy entry satisfied a scoped read: %v %v", ok, err)
	}
	if _, ok, _ := newMemBlobsWith(inner.m).Get(ctx, "prediction-abc123"); !ok {
		t.Fatal("setup: the raw entry is there for an unscoped reader")
	}
}

func newMemBlobsWith(m map[string][]byte) *memBlobs { return &memBlobs{m: m} }

func TestScopedBlobsFailClosedWithoutATrustedOperation(t *testing.T) {
	f := newFixture(t)
	cache := f.rt.ScopedBlobs(newMemBlobs(), "engine")
	if _, ok, err := cache.Get(context.Background(), "k"); ok || !errors.Is(err, enforce.ErrBlocked) {
		t.Fatalf("%v %v", ok, err)
	}
	if err := cache.Put(context.Background(), "k", []byte("v")); !errors.Is(err, enforce.ErrBlocked) {
		t.Fatalf("%v", err)
	}
	pub := f.rt.BindPublic(context.Background())
	if _, _, err := cache.Get(pub, "k"); err == nil {
		t.Fatal("a public operation has no private cache")
	}
}

func TestScopedBlobsMissAfterDeletionAndRejectMovedBlobs(t *testing.T) {
	f := newFixture(t)
	inner := newMemBlobs()
	cache := f.rt.ScopedBlobs(inner, "engine")
	ctx, _ := f.bind(t, "t1", "c1")
	c2, _ := f.bind(t, "t1", "c2")
	_ = cache.Put(ctx, "k", []byte("v1"))
	_ = cache.Put(c2, "k", []byte("v2"))
	// a blob copied under another scope's storage key does not open (AAD)
	var k1, k2 string
	for k, v := range inner.m {
		if string(v) != "" && k1 == "" {
			k1 = k
		} else {
			k2 = k
		}
	}
	inner.m[k1], inner.m[k2] = inner.m[k2], inner.m[k1]
	if v, ok, _ := cache.Get(ctx, "k"); ok {
		t.Fatalf("a swapped blob opened: %q", v)
	}
	inner.m[k1], inner.m[k2] = inner.m[k2], inner.m[k1]
	f.clock.Advance(3 * time.Second) // past the recheck window
	if err := f.rt.Service().DeleteCase(context.Background(), alice("t1"), "t1", "c1"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := cache.Get(ctx, "k"); ok || err == nil {
		t.Fatalf("a deleted case must not serve its cache: %q %v %v", v, ok, err)
	}
	if err := cache.Put(ctx, "k2", []byte("late")); err == nil {
		t.Fatal("a late write for a deleted case must fail")
	}
	if v, ok, _ := cache.Get(c2, "k"); !ok || string(v) != "v2" {
		t.Fatal("another case must be unaffected")
	}
}

func TestMemoIsScopedAndAudienceSeparated(t *testing.T) {
	f := newFixture(t)
	m := f.rt.NewMemo("idempotency", 8, time.Minute)
	ctx, _ := f.bind(t, "t1", "c1")
	if !m.Put(ctx, enforce.AudienceHuman, "key-1", "human payload with names") {
		t.Fatal("put")
	}
	if v, ok := m.Get(ctx, enforce.AudienceHuman, "key-1"); !ok || v != "human payload with names" {
		t.Fatal("same scope and audience must hit")
	}
	if _, ok := m.Get(ctx, enforce.AudienceModel, "key-1"); ok {
		t.Fatal("a human entry must never be replayed to a model audience")
	}
	c2, _ := f.bind(t, "t1", "c2")
	if _, ok := m.Get(c2, enforce.AudienceHuman, "key-1"); ok {
		t.Fatal("another case read the entry")
	}
	if m.Put(context.Background(), enforce.AudienceModel, "k", 1) {
		t.Fatal("no operation: nothing may be cached")
	}
	if _, ok := m.Get(context.Background(), enforce.AudienceModel, "k"); ok {
		t.Fatal("no operation: no hit")
	}
	f.clock.Advance(3 * time.Second)
	_ = f.rt.Service().DeleteCase(context.Background(), alice("t1"), "t1", "c1")
	if _, ok := m.Get(ctx, enforce.AudienceHuman, "key-1"); ok {
		t.Fatal("a deleted case must not serve memoized state")
	}
}

func TestMemoExpiresAndBounds(t *testing.T) {
	f := newFixture(t)
	m := f.rt.NewMemo("flights", 2, 10*time.Second)
	ctx, _ := f.bind(t, "t1", "c1")
	m.Put(ctx, enforce.AudienceModel, "a", 1)
	m.Put(ctx, enforce.AudienceModel, "b", 2)
	m.Put(ctx, enforce.AudienceModel, "c", 3)
	if _, ok := m.Get(ctx, enforce.AudienceModel, "a"); ok {
		t.Fatal("the oldest entry must be evicted")
	}
	f.clock.Advance(11 * time.Second)
	if _, ok := m.Get(ctx, enforce.AudienceModel, "c"); ok {
		t.Fatal("entries expire")
	}
}

func TestCacheKeysCarryNoClientValueAndSeparateAudiences(t *testing.T) {
	f := newFixture(t)
	_, op := f.bind(t, "t1", "c1")
	_, op2 := f.bind(t, "t1", "c2")
	idem := "client-chosen-idempotency-key-for-" + secretName
	k := op.CacheKey(enforce.AudienceHuman, idem)
	if strings.Contains(k, "client") || strings.Contains(k, "Tarquin") || !strings.HasPrefix(k, "ck1_") {
		t.Fatalf("key: %s", k)
	}
	if k == op.CacheKey(enforce.AudienceModel, idem) || k == op2.CacheKey(enforce.AudienceHuman, idem) {
		t.Fatal("audience and case must separate keys")
	}
	if k != op.CacheKey(enforce.AudienceHuman, idem) {
		t.Fatal("keys must be stable")
	}
}

var _ = confidential.PurposeHuman

func TestScopeReaderAnswersAreCachedPerScopeOnly(t *testing.T) {
	f := newFixture(t)
	var calls int
	model := &llm.Fake{Respond: func(llm.Request) (llm.Response, error) {
		calls++
		return llm.Response{Text: `{"verdict":"in","lean":"","quote":"q","reason":"r"}`}, nil
	}}
	sf, err := adcvd.NewScopeFirst(model, "reader-model")
	if err != nil {
		t.Fatal(err)
	}
	sf.WithMemo(f.rt.NewMemo("scope-reader", 64, time.Minute).For(enforce.AudienceModel))
	cand := adcvd.Candidate{Product: "Widgets", Country: "Vietnam", Scope: "Widgets of cotton."}
	c1, _ := f.bind(t, "t1", "c1")
	for i := 0; i < 3; i++ {
		if _, err := sf.Read(c1, "cotton widget", cand); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("one scope, three reads: %d model calls", calls)
	}
	c2, _ := f.bind(t, "t1", "c2")
	if _, err := sf.Read(c2, "cotton widget", cand); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("another case must not share the answer: %d", calls)
	}
	for i := 0; i < 2; i++ {
		if _, err := sf.Read(context.Background(), "cotton widget", cand); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 4 {
		t.Fatalf("without an operation nothing is cached: %d", calls)
	}
}

func TestFlightKeysAreScopedAndSeparateAudiences(t *testing.T) {
	f := newFixture(t)
	c1, _ := f.bind(t, "t1", "c1")
	c2, _ := f.bind(t, "t1", "c2")
	k1, ok := f.rt.FlightKey(c1, "idem:case_x:client-key")
	if !ok || strings.Contains(k1, "client-key") || k1 != mustKey(f, c1) {
		t.Fatalf("%q %v", k1, ok)
	}
	if k2, _ := f.rt.FlightKey(c2, "idem:case_x:client-key"); k2 == k1 {
		t.Fatal("another case must not share a flight key")
	}
	// the MCP audience gets a different key for the same inputs
	f.grant("t1", "c1")
	sc := f.scope("t1", "c1", 1)
	comp, err := f.rt.Service().Compile(context.Background(), alice("t1"), sc, confidential.PurposeMCPModel, func(*confidential.Projector) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	mctx, _, err := f.rt.BindCompiled(context.Background(), alice("t1"), confidential.PurposeMCPModel, comp)
	if err != nil {
		t.Fatal(err)
	}
	if km, _ := f.rt.FlightKey(mctx, "idem:case_x:client-key"); km == k1 {
		t.Fatal("a model audience must never be keyed into a human audience's replay")
	}
	if _, ok := f.rt.FlightKey(context.Background(), "k"); ok {
		t.Fatal("no operation, no flight scope")
	}
	if _, ok := f.rt.FlightKey(f.rt.BindPublic(context.Background()), "k"); ok {
		t.Fatal("a public query is not deduplicated or kept")
	}
	f.clock.Advance(3 * time.Second)
	_ = f.rt.Service().DeleteCase(context.Background(), alice("t1"), "t1", "c1")
	if _, ok := f.rt.FlightKey(c1, "k"); ok {
		t.Fatal("a deleted case must not join or replay")
	}
}

func mustKey(f *fixture, ctx context.Context) string {
	k, _ := f.rt.FlightKey(ctx, "idem:case_x:client-key")
	return k
}

// Writes, replays and flight keys never use the amortized validation window.
func TestCacheWritesAndFlightKeysRevalidateInsideTheReadWindow(t *testing.T) {
	type env struct {
		name string
		hit  func(f *fixture) // an access change, applied with NO clock advance
	}
	for _, tc := range []env{
		{"case deleted", func(f *fixture) {
			if err := f.rt.Service().DeleteCase(context.Background(), alice("t1"), "t1", "c1"); err != nil {
				t.Fatal(err)
			}
		}},
		{"access revoked", func(f *fixture) { f.auth.Revoke("t1", "alice", "c1") }},
		{"newer source version", func(f *fixture) {
			f.auth.RegisterSource("t1", "c1", "src-1", 2)
			f.bindAt(t, "t1", "c1", 2)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			inner := newMemBlobs()
			blobs := f.rt.ScopedBlobs(inner, "engine")
			memo := f.rt.NewMemo("flights", 8, time.Minute)
			ctx, _ := f.bind(t, "t1", "c1")
			if err := blobs.Put(ctx, "warm", []byte("v")); err != nil { // sets the validation timestamp
				t.Fatal(err)
			}
			f.clock.Advance(time.Second) // still inside the 2s read window
			tc.hit(f)
			if err := blobs.Put(ctx, "late", []byte("v")); err == nil {
				t.Fatal("a cache write inside the read window must still be validated")
			}
			if len(inner.m) != 1 {
				t.Fatalf("a refused write reached storage: %d entries", len(inner.m))
			}
			if memo.Put(ctx, enforce.AudienceModel, "k", 1) {
				t.Fatal("a memo write inside the read window must still be validated")
			}
			if _, ok := f.rt.FlightKey(ctx, "idem:x"); ok {
				t.Fatal("a flight or replay key inside the read window must still be validated")
			}
		})
	}
}

type deletingBlobs struct {
	*memBlobs
	onPut func()
	dels  []string
}

func (d *deletingBlobs) Put(ctx context.Context, k string, v []byte) error {
	if d.onPut != nil {
		d.onPut() // the case is deleted AFTER validation, BEFORE the write lands
	}
	return d.memBlobs.Put(ctx, k, v)
}

func (d *deletingBlobs) Delete(_ context.Context, k string) error {
	d.dels = append(d.dels, k)
	delete(d.m, k)
	return nil
}

// A late result: validation passes, then the case is deleted, then the write
// lands. The write reports failure, the entry is removed, and anything that
// remained would still be unreadable (every Get validates against the case).
func TestALateCacheWriteForADeletedCaseIsRemovedAndNeverReadable(t *testing.T) {
	f := newFixture(t)
	inner := &deletingBlobs{memBlobs: newMemBlobs()}
	blobs := f.rt.ScopedBlobs(inner, "engine")
	ctx, _ := f.bind(t, "t1", "c1")
	inner.onPut = func() {
		if err := f.rt.Service().DeleteCase(context.Background(), alice("t1"), "t1", "c1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := blobs.Put(ctx, "late-result", []byte("v")); err == nil {
		t.Fatal("a write that raced a deletion must report failure")
	}
	if len(inner.m) != 0 || len(inner.dels) != 1 {
		t.Fatalf("the late entry must be physically removed: %d left, %d deletes", len(inner.m), len(inner.dels))
	}
	// even if physical removal had failed, no read can reach it
	inner.onPut = nil
	inner.m["sc1_orphan"] = []byte("sv1:x")
	if _, ok, err := blobs.Get(ctx, "late-result"); ok || err == nil {
		t.Fatalf("a deleted case must not serve anything: %v %v", ok, err)
	}
}

func TestMemoEvictionAfterExpiryAndRePutKeepsLiveEntries(t *testing.T) {
	f := newFixture(t)
	m := f.rt.NewMemo("flights", 3, 10*time.Second)
	ctx, _ := f.bind(t, "t1", "c1")
	for _, k := range []string{"a", "b", "c"} {
		m.Put(ctx, enforce.AudienceModel, k, k)
	}
	f.clock.Advance(11 * time.Second)
	if _, ok := m.Get(ctx, enforce.AudienceModel, "a"); ok {
		t.Fatal("a must have expired")
	}
	if !m.Put(ctx, enforce.AudienceModel, "a", "a2") {
		t.Fatal("re-put")
	}
	if v, ok := m.Get(ctx, enforce.AudienceModel, "a"); !ok || v != "a2" {
		t.Fatal("a freshly re-written entry must not be evicted by a stale ordering record")
	}
	for i := 0; i < 20; i++ {
		m.Put(ctx, enforce.AudienceModel, fmt.Sprint("k", i), i)
	}
	if n := m.Len(); n > 3 {
		t.Fatalf("the memo must stay within its bound: %d", n)
	}
}

func TestAnMCPModelOperationCannotUseTheHumanAudience(t *testing.T) {
	f := newFixture(t)
	m := f.rt.NewMemo("replay", 8, time.Minute)
	f.grant("t1", "c1")
	comp, err := f.rt.Service().Compile(context.Background(), alice("t1"), f.scope("t1", "c1", 1), confidential.PurposeMCPModel, func(*confidential.Projector) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	mctx, _, err := f.rt.BindCompiled(context.Background(), alice("t1"), confidential.PurposeMCPModel, comp)
	if err != nil {
		t.Fatal(err)
	}
	hctx, _ := f.bind(t, "t1", "c1")
	if !m.Put(hctx, enforce.AudienceHuman, "k", "restored names") {
		t.Fatal("a product operation may keep a human-audience entry")
	}
	if _, ok := m.Get(mctx, enforce.AudienceHuman, "k"); ok {
		t.Fatal("an MCP model operation must not read a human-audience entry")
	}
	if m.Put(mctx, enforce.AudienceHuman, "k2", 1) {
		t.Fatal("an MCP model operation must not write a human-audience entry")
	}
	if !m.Put(mctx, enforce.AudienceModel, "k3", 1) {
		t.Fatal("the model audience still works")
	}
}
