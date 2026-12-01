package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/adcvd"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/blob"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// guardWait bounds how long a test waits for an event that must happen; it
// only turns a hang into a failure and is never what a test measures.
const guardWait = 20 * time.Second

// barrierModel is the raw model of these tests: every call is counted,
// announced on entered and then held until the gate opens or its context ends.
type barrierModel struct {
	calls   atomic.Int64
	entered chan struct{}
	gate    chan struct{}
	gmu     sync.Mutex
	fail    atomic.Bool
	// failOn, when set, makes a reading whose prompt contains it fail; screenAll
	// lets every order of the pool through the screen.
	failOn    atomic.Pointer[string]
	screenAll bool
	// onRead runs inside a reading call, before it answers.
	onRead func()
	smu    sync.Mutex
	seen   []llm.Request
}

func (m *barrierModel) Provider() string { return "fake" }

// hold makes later calls wait on a fresh barrier, which the returned func opens.
func (m *barrierModel) hold() func() {
	g := make(chan struct{})
	m.gmu.Lock()
	m.gate = g
	m.gmu.Unlock()
	return func() { close(g) }
}

func (m *barrierModel) barrier() chan struct{} {
	m.gmu.Lock()
	defer m.gmu.Unlock()
	return m.gate
}

func (m *barrierModel) Generate(ctx context.Context, req llm.Request) (llm.Response, error) {
	m.calls.Add(1)
	m.smu.Lock()
	m.seen = append(m.seen, req)
	m.smu.Unlock()
	select {
	case m.entered <- struct{}{}:
	default:
	}
	select {
	case <-m.barrier():
	case <-ctx.Done():
		return llm.Response{}, ctx.Err()
	}
	if m.fail.Load() {
		return llm.Response{}, context.DeadlineExceeded
	}
	if strings.Contains(req.System, "screen which") {
		if m.screenAll {
			return llm.Response{Text: `{"possible":[1,2]}`}, nil
		}
		return llm.Response{Text: `{"possible":[1]}`}, nil
	}
	if f := m.failOn.Load(); f != nil && len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, *f) {
		return llm.Response{}, context.DeadlineExceeded
	}
	if m.onRead != nil {
		m.onRead()
	}
	return llm.Response{Text: `{"verdict":"in","lean":"in","quote":"diamond sawblades and parts thereof","reason":"x"}`}, nil
}

type privacyReadEnv struct {
	a        *api
	cs       *store.Memory
	kv       *txstore.MemKV
	model    *barrierModel
	memo     *enforce.Memo
	finished chan struct{}
}

func newPrivacyReadEnv(t *testing.T) *privacyReadEnv { return newPrivacyReadEnvIn(t, "") }

// newPrivacyReadEnvIn is newPrivacyReadEnv with the readings also kept in dir
// through the runtime's scoped blobs, as the server does.
func newPrivacyReadEnvIn(t *testing.T, dir string) *privacyReadEnv {
	t.Helper()
	if dir == "" {
		return newPrivacyReadEnvWith(t, nil)
	}
	return newPrivacyReadEnvWith(t, func(*enforce.Runtime) blob.Store { return blob.Dir{Dir: dir} })
}

// newPrivacyReadEnvWith keeps the readings in the store inner makes, wrapped
// in the runtime's scoped blobs; nil keeps them in memory only.
func newPrivacyReadEnvWith(t *testing.T, inner func(*enforce.Runtime) blob.Store) *privacyReadEnv {
	t.Helper()
	e := &privacyReadEnv{
		cs:       store.NewMemory(),
		model:    &barrierModel{entered: make(chan struct{}, 64), gate: make(chan struct{})},
		finished: make(chan struct{}, 64),
	}
	d := Deps{Cases: e.cs}
	e.kv = enableWorkflowPrivacy(t, &d)
	sf, err := adcvd.NewScopeFirst(d.Privacy.GuardModel(e.model, "adcvd-test"), "reader-test")
	if err != nil {
		t.Fatal(err)
	}
	e.memo = d.Privacy.NewMemo("scope-reader", 64, time.Hour)
	sf.WithMemo(e.memo.For(enforce.AudienceModel))
	sf.SetPublicBinder(enforce.BindPublicText)
	if inner != nil {
		sf.SetScopedStore(d.Privacy.ScopedBlobs(inner(d.Privacy), "adcvd"))
	}
	d.ADCVD = adcvd.NewTable("test-v1", "2026-11-27", []adcvd.Order{
		{Case: "A-570-900", Type: "AD", Country: "China", Product: "Diamond Sawblades and Parts Thereof", Status: "active", HTS: []string{"8202.39.00.00"}, ScopeText: sawScope},
	})
	d.ADCVDScopeFirst = sf
	e.a = &api{d: d, flights: newPlanFlights()}
	e.a.flights.scope = d.FlightKey
	e.a.flights.detach = func(ctx context.Context) (context.Context, func(), error) {
		c, fin, err := e.a.detachPrivacy(ctx)
		if err != nil {
			return c, fin, err
		}
		return c, func() { fin(); e.finished <- struct{}{} }, nil
	}
	return e
}

func (e *privacyReadEnv) newCase(t *testing.T, id, owner string) store.Case {
	t.Helper()
	c := store.Case{ID: id, Owner: owner, Product: &domain.Product{
		Name:       "Stone saw",
		Components: []domain.Component{{Name: "diamond blade", MadeIn: "China", HTS: "8202.39.00.00"}},
	}}
	if err := e.cs.Put(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

// read is one case GET: its own privacy operation around adcvdCaseScopeFirst.
func (e *privacyReadEnv) read(t *testing.T, c store.Case, model bool) *adcvd.Result {
	t.Helper()
	r := httptest.NewRequest("GET", "/v1/cases/"+c.ID, nil)
	if model {
		r = r.WithContext(confidential.WithModelAudience(r.Context()))
	}
	r.Pattern = "GET /v1/cases/{id}"
	r.SetPathValue("id", c.ID)
	next, end, err := e.a.privacyView(r, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer end()
	res := e.a.adcvdCaseScopeFirst(c, next.Context())
	if res == nil {
		t.Fatal("no check answer")
	}
	return res
}

func (e *privacyReadEnv) leases(t *testing.T) int { return storedLeases(t, e.kv) }

func (e *privacyReadEnv) await(t *testing.T, ch chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(guardWait):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// drain forgets model-call announcements of finished checks.
func (e *privacyReadEnv) drain() {
	for {
		select {
		case <-e.model.entered:
		default:
			return
		}
	}
}

func (e *privacyReadEnv) flightsStarted() int {
	e.a.flights.mu.Lock()
	defer e.a.flights.mu.Unlock()
	return e.a.flights.started
}

func withCaseTimes(t *testing.T, wait, within time.Duration) {
	w, wi := adcvdCaseWait, adcvdCaseWithin
	adcvdCaseWait, adcvdCaseWithin = wait, within
	t.Cleanup(func() { adcvdCaseWait, adcvdCaseWithin = w, wi })
}

func partOf(t *testing.T, res *adcvd.Result) (string, string) {
	t.Helper()
	if len(res.Parts) != 1 {
		t.Fatalf("parts = %v", res.Parts)
	}
	return res.Parts[0].Status, res.Parts[0].Reason
}

// A privacy-bound read answers at once while the model call is held, the
// check keeps its own lease after the request ended, and when the barrier
// opens it fills the scope memo: the next read gets the answer with no new
// model call and no lease left behind.
func TestPrivacyReadReturnsBeforeTheModelAndTheChildCompletesTheMemo(t *testing.T) {
	withCaseTimes(t, 20*time.Millisecond, 120*time.Second)
	e := newPrivacyReadEnv(t)
	c := e.newCase(t, "c1", "o1")

	res := e.read(t, c, false)
	if st, why := partOf(t, res); st != adcvd.StatusNotChecked || why != adcvdCasePending {
		t.Fatalf("first read = %s %q, want still being checked", st, why)
	}
	e.await(t, e.model.entered, "the model call of the background check")
	if n := e.leases(t); n != 1 {
		t.Fatalf("after the request ended %d leases are held, want only the check's own", n)
	}
	close(e.model.gate)
	e.await(t, e.finished, "the check to end")
	if n := e.leases(t); n != 0 {
		t.Fatalf("%d leases left after the check ended", n)
	}
	if n := e.model.calls.Load(); n != 2 {
		t.Fatalf("%d model calls, want one screen and one read", n)
	}
	if e.memo.Len() != 2 {
		t.Fatalf("memo holds %d readings, want 2", e.memo.Len())
	}

	adcvdCaseWait = 20 * time.Second
	res = e.read(t, c, false)
	if st, _ := partOf(t, res); st != adcvd.StatusPossible {
		t.Fatalf("next read = %s, want the finished answer", st)
	}
	if n := e.flightsStarted(); n != 1 {
		t.Fatalf("the memoized read started a second flight (%d)", n)
	}
	if n := e.model.calls.Load(); n != 2 {
		t.Fatalf("the next read made %d more model calls", n-2)
	}
	if n := e.leases(t); n != 0 {
		t.Fatalf("%d leases left", n)
	}
}

// Readers of one case and version authorised alike share one check.
func TestPrivacyReadsOfOneCaseShareOneFill(t *testing.T) {
	withCaseTimes(t, 20*time.Millisecond, 120*time.Second)
	e := newPrivacyReadEnv(t)
	c := e.newCase(t, "c1", "o1")
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if st, _ := partOf(t, e.read(t, c, false)); st != adcvd.StatusNotChecked {
				t.Errorf("a read finished early: %s", st)
			}
		}()
	}
	wg.Wait()
	e.await(t, e.model.entered, "the model call")
	if n := e.flightsStarted(); n != 1 {
		t.Fatalf("%d checks started for 5 reads of one case", n)
	}
	close(e.model.gate)
	e.await(t, e.finished, "the check to end")
	if n := e.model.calls.Load(); n != 2 {
		t.Fatalf("%d model calls, want one screen and one read", n)
	}
}

// Another tenant's or case's read, or the model audience of the same case,
// never joins a check; and the existing limiter lets one check at a time
// reach the model.
func TestPrivacyReadsNeverJoinAcrossTenantCaseOrAudienceAndFillsAreLimited(t *testing.T) {
	withCaseTimes(t, 20*time.Millisecond, 120*time.Second)
	e := newPrivacyReadEnv(t)
	a := e.newCase(t, "ca", "tenant-a")
	b := e.newCase(t, "cb", "tenant-b")
	e.read(t, a, false)
	e.read(t, b, false)
	e.read(t, a, true)
	if n := e.flightsStarted(); n != 3 {
		t.Fatalf("%d checks for 3 different scopes", n)
	}
	e.await(t, e.model.entered, "the first model call")
	if n := e.model.calls.Load(); n != 1 {
		t.Fatalf("%d model calls in flight at once, want the limiter's 1", n)
	}
	close(e.model.gate)
	for i := 0; i < 3; i++ {
		e.await(t, e.finished, "a check to end")
	}
	if n := e.leases(t); n != 0 {
		t.Fatalf("%d leases left", n)
	}
}

// A case changed or deleted while its check runs gets no replayed answer and
// no memo entry from the part not yet read, and the check's lease ends.
func TestPrivacyReadChangedOrDeletedMidFlightPublishesNothing(t *testing.T) {
	for name, change := range map[string]func(*privacyReadEnv){
		"version bump": func(e *privacyReadEnv) {
			if _, err := e.cs.Update(context.Background(), "c1", func(c *store.Case) error { c.Facts = "changed"; return nil }); err != nil {
				panic(err)
			}
		},
		"deletion": func(e *privacyReadEnv) {
			if err := e.cs.Delete(context.Background(), "c1"); err != nil {
				panic(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			withCaseTimes(t, 20*time.Second, 120*time.Second)
			e := newPrivacyReadEnv(t)
			c := e.newCase(t, "c1", "o1")
			e.model.onRead = func() { change(e) }
			close(e.model.gate)
			res := e.read(t, c, false)
			if st, _ := partOf(t, res); st == adcvd.StatusPossible {
				t.Fatalf("a read of a changed case got the replayed answer %s", st)
			}
			e.await(t, e.finished, "the check to end")
			if n := e.model.calls.Load(); n != 2 {
				t.Fatalf("%d model calls", n)
			}
			if e.memo.Len() > 1 {
				t.Fatalf("memo holds %d entries; the reading after the change must not be stored", e.memo.Len())
			}
			// A deleted case keeps its sealed lease rows; the check still ended.
			if n := e.leases(t); n != 0 && name != "deletion" {
				t.Fatalf("%d leases left", n)
			}
		})
	}
}

// A check queued behind another is dropped once its readers are gone, makes
// no model call, and leaves the limiter to the one that holds it.
func TestPrivacyQueuedFillIsCancelledWithoutTouchingTheModel(t *testing.T) {
	withCaseTimes(t, 20*time.Millisecond, 120*time.Second)
	e := newPrivacyReadEnv(t)
	a := e.newCase(t, "ca", "tenant-a")
	b := e.newCase(t, "cb", "tenant-b")
	e.read(t, a, false)
	e.await(t, e.model.entered, "the first check's model call")
	e.a.flights.grace = 10 * time.Millisecond
	e.read(t, b, false)
	e.await(t, e.finished, "the queued check to be cancelled")
	if n := e.model.calls.Load(); n != 1 {
		t.Fatalf("%d model calls, the queued check must make none", n)
	}
	if n := e.leases(t); n != 1 {
		t.Fatalf("%d leases held, want the running check's only", n)
	}
	close(e.model.gate)
	e.await(t, e.finished, "the first check to end")
	if n := e.leases(t); n != 0 {
		t.Fatalf("%d leases left", n)
	}
}

// A failing model and an expired budget both end the check with its lease
// and its limiter turn released.
func TestPrivacyFillErrorAndBudgetReleaseTheLeaseAndTheTurn(t *testing.T) {
	withCaseTimes(t, 20*time.Second, 120*time.Second)
	e := newPrivacyReadEnv(t)
	e.model.fail.Store(true)
	close(e.model.gate)
	failed := e.newCase(t, "ca", "tenant-a")
	if st, why := partOf(t, e.read(t, failed, false)); st != adcvd.StatusNotChecked || why != adcvdCasePending {
		t.Fatalf("failed check = %s %q", st, why)
	}
	e.await(t, e.finished, "the failed check to end")
	e.model.fail.Store(false)
	other := e.newCase(t, "cb", "tenant-b")
	if st, _ := partOf(t, e.read(t, other, false)); st != adcvd.StatusPossible {
		t.Fatalf("the next check = %s, the limiter turn was not released", st)
	}
	e.await(t, e.finished, "the next check to end")

	e = newPrivacyReadEnv(t)
	withCaseTimes(t, 20*time.Second, 20*time.Millisecond)
	late := e.newCase(t, "cc", "tenant-c")
	if st, why := partOf(t, e.read(t, late, false)); st != adcvd.StatusNotChecked || why != adcvdCasePending {
		t.Fatalf("over-budget check = %s %q", st, why)
	}
	e.await(t, e.finished, "the over-budget check to end")
	if n := e.leases(t); n != 0 {
		t.Fatalf("%d leases left", n)
	}
}

// Without a trusted flight scope (or any flights) the read never calls the
// model: parts needing a reading stay pending and nothing is leased.
func TestPrivacyReadWithoutAScopedFlightMakesNoModelCall(t *testing.T) {
	withCaseTimes(t, 20*time.Millisecond, 120*time.Second)
	for name, off := range map[string]func(*api){
		"no scope":   func(a *api) { a.flights.scope = nil },
		"no flights": func(a *api) { a.flights = nil },
		"scope refused": func(a *api) {
			a.flights.scope = func(context.Context, string) (string, bool) { return "", false }
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPrivacyReadEnv(t)
			off(e.a)
			c := e.newCase(t, "c1", "o1")
			if st, why := partOf(t, e.read(t, c, false)); st != adcvd.StatusNotChecked || why != adcvdCasePending {
				t.Fatalf("read = %s %q, want still being checked", st, why)
			}
			if n := e.model.calls.Load(); n != 0 {
				t.Fatalf("%d model calls without a scoped flight", n)
			}
			if n := e.leases(t); n != 0 {
				t.Fatalf("%d leases", n)
			}
		})
	}
}

func (e *privacyReadEnv) twoParts(c store.Case) store.Case {
	c.Product = &domain.Product{Name: "Stone saw", Components: []domain.Component{
		{Name: "diamond blade", MadeIn: "China", HTS: "8202.39.00.00"},
		{Name: "diamond segment", MadeIn: "China", HTS: "8202.39.00.00"},
	}}
	return c
}

// A case whose readings are all memoized answers at once while another case's
// check holds the one global fill turn: no raw call, no new lease, no flight.
func TestPrivacyCachedCaseAnswersWhileAnotherCaseHoldsTheFill(t *testing.T) {
	withCaseTimes(t, 20*time.Second, 120*time.Second)
	e := newPrivacyReadEnv(t)
	a := e.newCase(t, "ca", "tenant-a")
	b := e.newCase(t, "cb", "tenant-b")
	open := e.model.hold()
	open()
	if st, _ := partOf(t, e.read(t, a, false)); st != adcvd.StatusPossible {
		t.Fatalf("case A = %s", st)
	}
	e.await(t, e.finished, "case A's check to end")
	e.drain()

	release := e.model.hold()
	adcvdCaseWait = 20 * time.Millisecond
	if st, _ := partOf(t, e.read(t, b, false)); st != adcvd.StatusNotChecked {
		t.Fatalf("case B = %s, want pending", st)
	}
	e.await(t, e.model.entered, "case B's model call")
	calls, started := e.model.calls.Load(), e.flightsStarted()
	if st, _ := partOf(t, e.read(t, a, false)); st != adcvd.StatusPossible {
		t.Fatalf("cached case A under B's barrier = %s, want the memoized answer", st)
	}
	if n := e.model.calls.Load(); n != calls {
		t.Fatalf("the cached read made %d raw calls", n-calls)
	}
	if n := e.flightsStarted(); n != started {
		t.Fatalf("the cached read started %d flights", n-started)
	}
	if n := e.leases(t); n != 1 {
		t.Fatalf("%d leases held, want only B's check", n)
	}
	release()
	e.await(t, e.finished, "case B's check to end")
}

// A part memoized under the reader's operation is answered at once; the rest
// stay pending and are read by the flight, whose first call is for the part
// that was missing.
func TestPrivacyPartialMemoAnswersKnownPartsAndLeavesTheRestPending(t *testing.T) {
	withCaseTimes(t, 20*time.Second, 120*time.Second)
	e := newPrivacyReadEnv(t)
	c := e.newCase(t, "c1", "o1")
	e.model.hold()()
	e.read(t, c, false)
	e.await(t, e.finished, "the first check to end")
	e.drain()
	adcvdCaseWait = 20 * time.Millisecond
	release := e.model.hold()
	res := e.read(t, e.twoParts(c), false)
	if len(res.Parts) != 2 || res.Parts[0].Status != adcvd.StatusPossible || res.Parts[1].Status != adcvd.StatusNotChecked || res.Parts[1].Reason != adcvdCasePending {
		t.Fatalf("parts = %+v", res.Parts)
	}
	e.await(t, e.model.entered, "the missing part's model call")
	if n := e.model.calls.Load(); n != 3 {
		t.Fatalf("%d calls, want the 2 of the first check and 1 screen of the missing part", n)
	}
	release()
	e.await(t, e.finished, "the second check to end")
}

// Memoized readings are not handed to a case that was deleted, changed, or
// belongs to another tenant or case.
func TestPrivacyMemoIsNotReplayedAfterDeleteVersionChangeOrToAnotherScope(t *testing.T) {
	withCaseTimes(t, 20*time.Millisecond, 120*time.Second)
	e := newPrivacyReadEnv(t)
	a := e.newCase(t, "ca", "tenant-a")
	other := e.newCase(t, "cb", "tenant-b")
	e.model.hold()()
	adcvdCaseWait = 20 * time.Second
	e.read(t, a, false)
	e.await(t, e.finished, "the check to end")
	e.drain()
	adcvdCaseWait = 20 * time.Millisecond
	release := e.model.hold()
	calls := e.model.calls.Load()

	// A reader bound before the deletion no longer gets the memoized answer.
	r := httptest.NewRequest("GET", "/v1/cases/"+a.ID, nil)
	r.Pattern = "GET /v1/cases/{id}"
	r.SetPathValue("id", a.ID)
	next, end, err := e.a.privacyView(r, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	started := e.flightsStarted()
	if err := e.cs.Delete(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	res := e.a.adcvdCaseScopeFirst(a, next.Context())
	end()
	if st, _ := partOf(t, res); st != adcvd.StatusNotChecked {
		t.Fatalf("deleted case got %s", st)
	}
	if e.model.calls.Load() != calls || e.flightsStarted() != started {
		t.Fatal("a deleted case's read reached the model or a flight")
	}

	if st, _ := partOf(t, e.read(t, other, false)); st != adcvd.StatusNotChecked {
		t.Fatalf("another tenant's case got %s", st)
	}
	e.await(t, e.model.entered, "the other case's model call")

	e2 := newPrivacyReadEnv(t)
	v := e2.newCase(t, "cv", "tenant-v")
	adcvdCaseWait = 20 * time.Second
	e2.model.hold()()
	e2.read(t, v, false)
	e2.await(t, e2.finished, "the check to end")
	e2.drain()
	adcvdCaseWait = 20 * time.Millisecond
	release2 := e2.model.hold()
	if _, err := e2.cs.Update(context.Background(), "cv", func(c *store.Case) error { c.Facts = "changed"; return nil }); err != nil {
		t.Fatal(err)
	}
	if st, _ := partOf(t, e2.read(t, v, false)); st != adcvd.StatusNotChecked {
		t.Fatalf("a changed case got %s", st)
	}
	release2()
	e2.await(t, e2.finished, "the changed case's check to end")
	release()
	e.await(t, e.finished, "the other case's check to end")
}

// One order's reading is memoized (positive) and another's is missing: the
// reader sees the known positive exposure marked as still being checked, the
// probe makes no raw call, the flight reads only the missing order, and the
// next read is complete with no flight.
func TestPrivacyPartlyReadPartIsStillBeingCheckedUntilEveryOrderIsRead(t *testing.T) {
	withCaseTimes(t, 20*time.Second, 120*time.Second)
	e := newPrivacyReadEnv(t)
	e.a.d.ADCVD = adcvd.NewTable("test-v1", "2026-11-27", []adcvd.Order{
		{Case: "A-570-900", Type: "AD", Country: "China", Product: "Diamond Sawblades and Parts Thereof", Status: "active", HTS: []string{"8202.39.00.00"}, ScopeText: sawScope},
		{Case: "A-570-901", Type: "AD", Country: "China", Product: "Diamond Grinding Wheels", Status: "active", HTS: []string{"8202.39.00.00"}, ScopeText: "The merchandise covered by the order is diamond grinding wheels and parts thereof, with a diamond abrasive layer, for grinding."},
	})
	e.model.screenAll = true
	c := e.newCase(t, "c1", "o1")
	fail := "Wheels from China"
	e.model.failOn.Store(&fail)
	e.model.hold()()
	res := e.read(t, c, false)
	st, why := partOf(t, res)
	if st != adcvd.StatusPossible || res.Parts[0].Unread != 1 {
		t.Fatalf("first run = %s %q unread %d, want a partly read positive part", st, why, res.Parts[0].Unread)
	}
	e.await(t, e.finished, "the first check to end")
	e.drain()
	if n := e.model.calls.Load(); n != 3 {
		t.Fatalf("%d calls, want a screen and two readings", n)
	}

	e.model.failOn.Store(nil)
	release := e.model.hold()
	adcvdCaseWait = 20 * time.Millisecond
	res = e.read(t, c, false)
	st, why = partOf(t, res)
	if st != adcvd.StatusPossible || len(res.Parts[0].Matches) != 1 || !strings.Contains(why, adcvdCasePending) {
		t.Fatalf("partly read part = %s %q matches %d, want the known exposure marked as still being checked", st, why, len(res.Parts[0].Matches))
	}
	e.await(t, e.model.entered, "the missing order's reading")
	if n := e.model.calls.Load(); n != 4 {
		t.Fatalf("%d calls, want only the missing order's reading added", n)
	}
	release()
	e.await(t, e.finished, "the second check to end")

	adcvdCaseWait = 20 * time.Second
	started := e.flightsStarted()
	res = e.read(t, c, false)
	st, why = partOf(t, res)
	if st != adcvd.StatusPossible || len(res.Parts[0].Matches) != 2 || strings.Contains(why, adcvdCasePending) || res.Parts[0].Unread != 0 {
		t.Fatalf("next read = %s %q matches %d unread %d, want it complete", st, why, len(res.Parts[0].Matches), res.Parts[0].Unread)
	}
	if e.flightsStarted() != started || e.model.calls.Load() != 4 {
		t.Fatal("the complete read started a flight or a call")
	}
}

// With the scoped store a case's answers survive a restart (a new runtime,
// memo and check over the same directory and key): the read answers at once
// with no model call and no flight. Another tenant or case with the same part
// text does not get them, and a deleted case's entry misses.
func TestPrivacyScopedStoreKeepsAnswersAcrossARestartAndStaysInItsScope(t *testing.T) {
	withCaseTimes(t, 20*time.Millisecond, 120*time.Second)
	dir := t.TempDir()
	e := newPrivacyReadEnvIn(t, dir)
	c := e.newCase(t, "c1", "o1")
	e.model.hold()()
	adcvdCaseWait = 20 * time.Second
	if st, _ := partOf(t, e.read(t, c, false)); st != adcvd.StatusPossible {
		t.Fatalf("first read = %s", st)
	}
	e.await(t, e.finished, "the check to end")

	adcvdCaseWait = 20 * time.Millisecond
	e2 := newPrivacyReadEnvIn(t, dir)
	release := e2.model.hold()
	c2 := e2.newCase(t, "c1", "o1")
	if st, _ := partOf(t, e2.read(t, c2, false)); st != adcvd.StatusPossible {
		t.Fatalf("read after restart = %s, want the stored answer", st)
	}
	if n := e2.model.calls.Load(); n != 0 {
		t.Fatalf("the restarted read made %d model calls", n)
	}
	if n := e2.flightsStarted(); n != 0 {
		t.Fatalf("the restarted read started %d flights", n)
	}

	otherCase := e2.newCase(t, "c2", "o1")
	if st, _ := partOf(t, e2.read(t, otherCase, false)); st != adcvd.StatusNotChecked {
		t.Fatalf("another case got %s", st)
	}
	e2.await(t, e2.model.entered, "the other case's model call")
	otherTenant := e2.newCase(t, "c3", "o2")
	if st, _ := partOf(t, e2.read(t, otherTenant, false)); st != adcvd.StatusNotChecked {
		t.Fatalf("another tenant got %s", st)
	}
	release()
	e2.await(t, e2.finished, "the other checks to end")
	e2.await(t, e2.finished, "the other checks to end")

	e3 := newPrivacyReadEnvIn(t, dir)
	e3.model.hold()
	c3 := e3.newCase(t, "c1", "o1")
	r := httptest.NewRequest("GET", "/v1/cases/"+c3.ID, nil)
	r.Pattern = "GET /v1/cases/{id}"
	r.SetPathValue("id", c3.ID)
	next, end, err := e3.a.privacyView(r, c3.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e3.cs.Delete(context.Background(), c3.ID); err != nil {
		t.Fatal(err)
	}
	res := e3.a.adcvdCaseScopeFirst(c3, next.Context())
	end()
	if st, _ := partOf(t, res); st != adcvd.StatusNotChecked {
		t.Fatalf("a deleted case got %s", st)
	}
	if n := e3.model.calls.Load(); n != 0 {
		t.Fatalf("a deleted case's read made %d model calls", n)
	}
}

// After a restart a stored answer is shown while another case holds the
// model.
func TestPrivacyQueuedCaseShowsStoredAnswersAfterARestart(t *testing.T) {
	withCaseTimes(t, 20*time.Millisecond, 120*time.Second)
	dir := t.TempDir()
	e := newPrivacyReadEnvIn(t, dir)
	a := e.newCase(t, "ca", "tenant-a")
	e.model.hold()()
	adcvdCaseWait = 20 * time.Second
	e.read(t, a, false)
	e.await(t, e.finished, "case A's check to end")

	adcvdCaseWait = 20 * time.Millisecond
	e2 := newPrivacyReadEnvIn(t, dir)
	release := e2.model.hold()
	b := e2.newCase(t, "cb", "tenant-b")
	if st, _ := partOf(t, e2.read(t, b, false)); st != adcvd.StatusNotChecked {
		t.Fatalf("case B = %s, want pending", st)
	}
	e2.await(t, e2.model.entered, "case B's model call")
	a2 := e2.newCase(t, "ca", "tenant-a")
	if st, _ := partOf(t, e2.read(t, a2, false)); st != adcvd.StatusPossible {
		t.Fatalf("case A under B's barrier = %s, want the stored answer", st)
	}
	release()
	e2.await(t, e2.finished, "case B's check to end")
}

// The check links what it stores to the case, so deleting the case through the
// purger removes the sealed blobs from the store itself.
func TestPrivacyScopedStoreEntriesArePurgedWithTheCase(t *testing.T) {
	withCaseTimes(t, 20*time.Millisecond, 120*time.Second)
	raw := &memBlob{m: map[string][]byte{}}
	refs := blob.NewMemoryRefs()
	tracked := blob.Track(raw, blob.StoreEngine, refs)
	e := newPrivacyReadEnvWith(t, func(*enforce.Runtime) blob.Store { return tracked })
	c := e.newCase(t, "case_0123456789ab", "o1")
	e.model.hold()()
	adcvdCaseWait = 20 * time.Second
	if st, _ := partOf(t, e.read(t, c, false)); st != adcvd.StatusPossible {
		t.Fatalf("read = %s", st)
	}
	e.await(t, e.finished, "the check to end")
	raw.mu.Lock()
	n := len(raw.m)
	raw.mu.Unlock()
	if n == 0 {
		t.Fatal("nothing was stored")
	}

	p := blob.Purger{Refs: refs, Stores: map[string]blob.Store{blob.StoreEngine: tracked}}
	rep, err := p.PurgeCase(context.Background(), c.ID, nil)
	if err != nil || rep.Deleted != n {
		t.Fatalf("purge = %+v %v, want %d deleted", rep, err, n)
	}
	raw.mu.Lock()
	defer raw.mu.Unlock()
	if len(raw.m) != 0 {
		t.Fatalf("%d blobs left in the store after the case was purged", len(raw.m))
	}
}
