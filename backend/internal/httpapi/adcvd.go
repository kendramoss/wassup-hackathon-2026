package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/adcvd"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/blob"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// adcvdMaxReads caps the model questions of one request.
const adcvdMaxReads = 60

// The case view runs the scope-first check on the first parts only;
// POST /v1/adcvd/check takes the rest (D959). The check runs in the
// background and a case read waits for it only briefly (#1077).
const (
	adcvdCaseParts = 10
	// adcvdCaseFills is how many cases are checked at once, so the check
	// leaves model slots for predictions and plans.
	adcvdCaseFills = 1
	// adcvdCaseKeep is how many case answers are kept in memory.
	adcvdCaseKeep = 512
)

// Variables so tests can shorten them.
var (
	// adcvdCaseWait is how long a case read waits for a check in progress.
	adcvdCaseWait = 2500 * time.Millisecond
	// adcvdPageWait is that wait for a signed-in page read: the pages do not
	// show the check, so the read does not hold the answer for it (#1259).
	adcvdPageWait = 25 * time.Millisecond
	// adcvdCaseWithin is the time budget of one background check.
	adcvdCaseWithin = 120 * time.Second
	// adcvdCaseRetry is how long an answer with unread parts is served before
	// the check runs again for them. Readings already made are kept by the
	// scope reader, so each run only asks what is still missing.
	adcvdCaseRetry = 30 * time.Second
)

// adcvdCasePending is the reason given for a part whose check is still
// running in the background.
const adcvdCasePending = "Still being checked. Open the case again in a minute, or check the part on its own."

// adcvdCheck answers POST /v1/adcvd/check: which parts may be subject to an
// active U.S. antidumping or countervailing duty order, from each part's HTS
// code and country of origin. Nothing stored (D939). Served only with
// ADCVD_CHECK=on. Deterministic and with no model call, unless
// ADCVD_SCOPE_READER=on: then a model reads each listed order's written scope
// against the part's name and an order is dropped only when the scope clearly
// points away from the part (D942, D943). With a scope-first check (D959) the
// route runs it instead: the parts need a name and an origin, and the HTS
// code is only a hint.
func (a *api) adcvdCheck(w http.ResponseWriter, r *http.Request) {
	var in adcvd.Input
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(in.Parts) == 0 {
		a.fail(w, r, fmt.Errorf("%w: at least one part is required", domain.ErrInvalid))
		return
	}
	if len(in.Parts) > adcvd.MaxParts {
		a.fail(w, r, fmt.Errorf("%w: at most %d parts", domain.ErrInvalid, adcvd.MaxParts))
		return
	}
	if a.d.ADCVDScopeFirst != nil {
		writeJSON(w, http.StatusOK, a.d.ADCVD.CheckScopeFirstCtx(r.Context(), in, a.d.ADCVDScopeFirst, adcvd.ScopeFirstMaxCalls))
		return
	}
	cfg := adcvd.Config{}
	if a.d.ADCVDReader != nil {
		cfg = adcvd.Config{ScopeTerms: true, MinScopeTerms: adcvd.MinScopeTerms, Reader: a.d.ADCVDReader, MaxReads: adcvdMaxReads}
	}
	writeJSON(w, http.StatusOK, a.d.ADCVD.CheckWith(in, cfg))
}

// adcvdCaseCheck is the screen of a case's parts, or nil when the check is
// off or no part gives an HTS code. It is computed when the case is read,
// from the stored product, and is never stored or fed back: the origin
// answer, the triage and every duty figure are exactly what they would be
// without it (D939).
func (a *api) adcvdCaseCheck(c store.Case, contexts ...context.Context) *adcvd.Result {
	if a.d.ADCVD == nil || c.Product == nil {
		return nil
	}
	if a.d.ADCVDScopeFirst != nil {
		return a.adcvdCaseScopeFirst(c, contexts...)
	}
	var in adcvd.Input
	any := false
	for _, comp := range c.Product.Components {
		if strings.TrimSpace(comp.HTS) != "" {
			any = true
		}
		in.Parts = append(in.Parts, adcvd.Part{Name: comp.Name, HTS: comp.HTS, Origin: comp.MadeIn})
	}
	if !any {
		return nil
	}
	if len(in.Parts) > adcvd.MaxParts {
		in.Parts = in.Parts[:adcvd.MaxParts]
	}
	res := a.d.ADCVD.Check(in)
	return &res
}

// adcvdCaseScopeFirst is the case view's scope-first check: the first parts
// that give a name and an origin. The check runs in the background, one case
// at a time, and its answer is kept in memory. Only the read that starts a
// check waits for it, at most adcvdCaseWait, and not at all when the check
// waits behind another case's. Otherwise a read gets the last answer, or
// every part that needs a model reading marked as still being checked, and
// the check goes on.
//
// A read that carries a privacy operation never shares the background cache
// below. Its check runs as a scoped plan flight under its own lease (see
// adcvdPrivacyScopeFirst): the read waits at most adcvdCaseWait and shows any
// part not yet read as still being checked, the check goes on for at most
// adcvdCaseWithin, and its readings are kept only in the scope-aware memo.
func (a *api) adcvdCaseScopeFirst(c store.Case, contexts ...context.Context) *adcvd.Result {
	var in adcvd.Input
	for _, comp := range c.Product.Components {
		if strings.TrimSpace(comp.Name) == "" || strings.TrimSpace(comp.MadeIn) == "" {
			continue
		}
		if len(in.Parts) == adcvdCaseParts {
			break
		}
		in.Parts = append(in.Parts, adcvd.Part{Name: comp.Name, HTS: comp.HTS, Origin: comp.MadeIn})
	}
	if len(in.Parts) == 0 {
		return nil
	}
	if ctx := privacyContext(contexts); privacyStateOf(ctx) != nil {
		return a.adcvdPrivacyScopeFirst(blob.WithOwner(ctx, c.ID), in) // stored answers are linked to the case (#875)
	}
	res := caseScopeCacheOf(a.d.ADCVDScopeFirst).get(a.d.ADCVD, a.d.ADCVDScopeFirst, in)
	return &res
}

// adcvdPrivacyScopeFirst runs the check of a privacy-bound read. The check is
// a flight keyed by tenant, case, source version, policy and audience, so
// readers of the same scope share one run and nobody else joins it. The run
// holds its own lease (the request's ends with the request), takes the one
// check turn of the case view, and stops after adcvdCaseWithin. Every model
// send and memo write in it re-checks that lease against the case, so a case
// changed or deleted meanwhile stores nothing. A reader gets the finished
// answer only if its own operation is still valid; otherwise, or when the
// wait ends first, or when no scoped flight is available, it gets the answer
// with no model call and every part needing a reading marked as pending.
func (a *api) adcvdPrivacyScopeFirst(ctx context.Context, in adcvd.Input) *adcvd.Result {
	t, sf := a.d.ADCVD, a.d.ADCVDScopeFirst
	pending := func() *adcvd.Result {
		res := caseScopePending(t, sf, in)
		return &res
	}
	reqOp, ok := enforce.OperationFrom(ctx)
	if !ok || a.flights == nil || a.d.Privacy == nil {
		return pending()
	}
	// What the scope memo already holds under the reader's own operation
	// needs no model call and no turn, whoever else is being checked. The
	// operation is re-validated after the lookup, so nothing memoized is
	// shown to a reader that is no longer authorised for this case version.
	cached := t.CheckScopeFirstCachedCtx(ctx, in, sf)
	if _, ok := a.d.Privacy.FlightKey(ctx, "adcvd:cached"); !ok {
		return pending()
	}
	missing := false
	for i := range cached.Parts {
		switch {
		case cached.Parts[i].Status == adcvd.StatusNotChecked:
			missing = true
			cached.Parts[i].Reason = adcvdCasePending
		case cached.Parts[i].Unread > 0:
			// Known exposure stays visible; the missing orders are still read.
			missing = true
			cached.Parts[i].Reason += " " + adcvdCasePending
		}
	}
	if !missing {
		return &cached
	}
	pending = func() *adcvd.Result {
		res := caseScopePending(t, sf, in)
		if _, ok := a.d.Privacy.FlightKey(ctx, "adcvd:cached"); !ok {
			return &res
		}
		for i := range res.Parts {
			if res.Parts[i].Status == adcvd.StatusNotChecked && cached.Parts[i].Status != adcvd.StatusNotChecked {
				res.Parts[i] = cached.Parts[i]
			}
		}
		return &res
	}
	key := caseScopeKey(in)
	wait := adcvdCaseWait
	if pageRead, _ := ctx.Value(adcvdPageReadKey{}).(bool); pageRead {
		wait = adcvdPageWait
	}
	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	body, _, err := a.flights.do(waitCtx, "adcvd:"+key, key, false, func(runCtx context.Context) (map[string]any, error) {
		// Without a detached lease of its own the run would be the request's
		// own and slow model calls would repeat on every read.
		if op, ok := enforce.OperationFrom(runCtx); !ok || op == reqOp {
			return nil, confidential.ErrDenied
		}
		res, err := a.adcvdPrivacyFill(runCtx, t, sf, in)
		return map[string]any{"result": res}, err
	})
	res, ok := body["result"].(adcvd.Result)
	if err != nil || !ok {
		return pending()
	}
	if _, ok := a.d.Privacy.FlightKey(ctx, "adcvd:done"); !ok {
		return pending()
	}
	res.Parts = append([]adcvd.PartResult(nil), res.Parts...)
	return &res
}

type adcvdPageReadKey struct{}

// adcvdPrivacyFill is the run of a privacy flight. ctx carries the flight's
// own operation; the request's privacy state is dropped from it.
func (a *api) adcvdPrivacyFill(ctx context.Context, t *adcvd.Table, sf *adcvd.ScopeFirst, in adcvd.Input) (adcvd.Result, error) {
	runCtx := context.WithValue(ctx, privacyStateKey{}, (*privacyState)(nil))
	within, cancel := context.WithTimeout(runCtx, adcvdCaseWithin)
	defer cancel()
	fills := caseScopeCacheOf(sf).fills
	select {
	case fills <- struct{}{}:
	case <-within.Done():
		return adcvd.Result{}, within.Err()
	}
	defer func() { <-fills }()
	res := caseScopeRun(within, t, sf, in)
	if _, ok := a.d.Privacy.FlightKey(runCtx, "adcvd:done"); !ok {
		return adcvd.Result{}, confidential.ErrStale
	}
	for i := range res.Parts {
		if res.Parts[i].Status == adcvd.StatusNotChecked {
			res.Parts[i].Reason = adcvdCasePending
		}
	}
	return res, nil
}

// caseScope is one case's check: running until done is closed, then res.
type caseScope struct {
	// started is closed when the check takes its turn; a read does not wait
	// for a check still waiting behind another case's.
	started  chan struct{}
	done     chan struct{}
	res      adcvd.Result
	complete bool
	at       time.Time
	// last is the previous run's answer, served while this one runs.
	last *adcvd.Result
}

type caseScopeCache struct {
	mu    sync.Mutex
	m     map[string]*caseScope
	fills chan struct{}
}

// caseScopeCaches holds one cache per scope reader, so the check's answers
// live as long as the reader's own readings.
var caseScopeCaches sync.Map

func caseScopeCacheOf(sf *adcvd.ScopeFirst) *caseScopeCache {
	if c, ok := caseScopeCaches.Load(sf); ok {
		return c.(*caseScopeCache)
	}
	c, _ := caseScopeCaches.LoadOrStore(sf, &caseScopeCache{m: map[string]*caseScope{}, fills: make(chan struct{}, adcvdCaseFills)})
	return c.(*caseScopeCache)
}

func caseScopeKey(in adcvd.Input) string {
	h := sha256.New()
	for _, p := range in.Parts {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x01", strings.TrimSpace(p.Name), strings.TrimSpace(p.HTS), strings.TrimSpace(p.Origin))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (cc *caseScopeCache) get(t *adcvd.Table, sf *adcvd.ScopeFirst, in adcvd.Input) adcvd.Result {
	key := caseScopeKey(in)
	cc.mu.Lock()
	e := cc.m[key]
	fresh := false
	if e != nil {
		select {
		case <-e.done:
			if e.complete || time.Since(e.at) < adcvdCaseRetry {
				cc.mu.Unlock()
				return e.res
			}
			prev := e.res
			e, fresh = cc.start(key, t, sf, in, &prev), true
		default:
		}
	} else {
		e, fresh = cc.start(key, t, sf, in, nil), true
	}
	cc.mu.Unlock()
	if !fresh {
		select {
		case <-e.done:
			return e.res
		default:
		}
		if e.last != nil {
			return *e.last
		}
		return caseScopePending(t, sf, in)
	}
	select {
	case <-e.started:
		timer := time.NewTimer(adcvdCaseWait)
		defer timer.Stop()
		select {
		case <-e.done:
			return e.res
		case <-timer.C:
		}
	default:
	}
	if e.last != nil {
		return *e.last
	}
	return caseScopePending(t, sf, in)
}

// start runs the check in the background; cc.mu is held.
func (cc *caseScopeCache) start(key string, t *adcvd.Table, sf *adcvd.ScopeFirst, in adcvd.Input, last *adcvd.Result) *caseScope {
	if len(cc.m) >= adcvdCaseKeep {
		for k, old := range cc.m {
			select {
			case <-old.done:
				delete(cc.m, k)
			default:
			}
		}
	}
	e := &caseScope{started: make(chan struct{}), done: make(chan struct{}), last: last}
	cc.m[key] = e
	// Take a free turn now, so a read that starts the check can wait for it.
	turn := false
	select {
	case cc.fills <- struct{}{}:
		turn = true
		close(e.started)
	default:
	}
	go func() {
		if !turn {
			cc.fills <- struct{}{}
			close(e.started)
		}
		defer func() { <-cc.fills }()
		ctx, cancel := context.WithTimeout(context.Background(), adcvdCaseWithin)
		defer cancel()
		res := caseScopeRun(ctx, t, sf, in)
		// A part left unread is checked again on a later read.
		complete := true
		for i := range res.Parts {
			if res.Parts[i].Status == adcvd.StatusNotChecked {
				complete = false
				res.Parts[i].Reason = adcvdCasePending
			}
		}
		cc.mu.Lock()
		e.res, e.complete, e.at = res, complete, time.Now()
		cc.mu.Unlock()
		close(e.done)
	}()
	return e
}

// caseScopeRun checks the parts one after another, so one case never has
// more than a part's readers waiting on the model while predictions and plans
// need it too. Each part asks at most a screen and ScopeFirstK readings.
func caseScopeRun(ctx context.Context, t *adcvd.Table, sf *adcvd.ScopeFirst, in adcvd.Input) adcvd.Result {
	var res adcvd.Result
	for i, p := range in.Parts {
		one := t.CheckScopeFirstCtx(ctx, adcvd.Input{Parts: []adcvd.Part{p}}, sf, adcvd.ScopeFirstMaxCalls)
		if i == 0 {
			res = one
			res.Parts = make([]adcvd.PartResult, 0, len(in.Parts))
		}
		res.Parts = append(res.Parts, one.Parts...)
	}
	return res
}

// caseScopePending is the answer while the check runs: with no model call
// allowed, a part that needs no reading, or whose readings the scope reader
// already keeps (in memory or its store), gets its answer and every other
// part is marked as still being checked.
func caseScopePending(t *adcvd.Table, sf *adcvd.ScopeFirst, in adcvd.Input) adcvd.Result {
	res := t.CheckScopeFirstCtx(context.Background(), in, sf, 0)
	for i := range res.Parts {
		if res.Parts[i].Status == adcvd.StatusNotChecked {
			res.Parts[i].Reason = adcvdCasePending
		}
	}
	return res
}
