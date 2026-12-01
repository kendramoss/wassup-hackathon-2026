package adcvd

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/blob"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

//go:embed data/scopefirst-prompts.json
var scopeFirstPromptsJSON []byte

// The prompts of the scope-first check are the ones D959 measured:
// eval/adcvd/real/screen-prompts.json and the version adcvd-scope-v4 of
// eval/adcvd/scope-reader-prompts.json (a test keeps the copies equal).
const (
	ScreenPromptVersion      = "adcvd-real-screen-v1"
	ScopeReaderPromptVersion = "adcvd-scope-v4"
)

// StatusPerson: the reader could not settle at least one order from the
// part's description and its best guess was that the part is outside; a
// person must read the scope. It is not a flag.
const StatusPerson = "person_must_check"

// Limits of the scope-first check.
const (
	// ScopeFirstK is the number of orders the retrieval proposes per part.
	ScopeFirstK = 12
	// ScopeFirstMaxCalls caps the model calls of one request; past it a part is not checked.
	ScopeFirstMaxCalls = 400

	scopeCallTimeout   = 60 * time.Second
	screenScopeChars   = 400
	scopeFirstScopeLen = 60000
	scopeFirstDescLen  = 600
	scopeFirstCacheMax = 4096
	scopeFirstReaders  = 4
)

type promptPair struct {
	Version string `json:"version"`
	System  string `json:"system"`
	User    string `json:"user"`
}

type scopeFirstPrompts struct {
	Screen promptPair `json:"screen"`
	Reader promptPair `json:"reader"`
}

// Reading is the scope reader's answer for one order and one part.
type Reading struct {
	Verdict Verdict
	// Lean is "in" or "out": the reader's best guess if it had to decide.
	Lean   string
	Quote  string
	Reason string
}

// Flag reports whether the reading flags the order: the reader answered in,
// or could not settle it and leaned in. This is the policy D959 measured.
func (r Reading) Flag() bool {
	return r.Verdict == VerdictIn || (r.Verdict == VerdictUnclear && r.Lean == "in")
}

// ScopeFirst is the scope-first check of D959: the retrieval proposes the
// orders of the part's country by product words, a name screen drops the
// orders the part plainly is not, and a reader reads each remaining order's
// whole written scope against the part. It keeps answers in memory for the
// life of the process, and in a store when one is set (SetStore), and never
// retries; an error is "no answer".
type ScopeFirst struct {
	model   llm.Model
	modelID string
	prompts scopeFirstPrompts
	store   blob.Store
	// storeScoped marks a store that already namespaces its keys by the
	// operation bound to ctx (tenant, case, source version, policy).
	storeScoped bool
	// storeTTL is how long a stored answer is kept; older ones miss.
	storeTTL time.Duration
	now      func() time.Time

	mu      sync.Mutex
	screens map[string][]bool
	reads   map[string]Reading
	memo    Memo
	bind    PublicBinder
}

// PublicBinder marks the byte ranges of a prompt's one message that the
// server wrote from its own order table, so privacy sends them as written.
type PublicBinder func(ctx context.Context, req llm.Request, public [][2]int) (context.Context, error)

// SetPublicBinder installs the privacy runtime's binder (#1161). Without it
// the whole prompt is minimized as customer text.
func (s *ScopeFirst) SetPublicBinder(b PublicBinder) { s.bind = b }

// fillPrompt fills tmpl. Every value except the customer's description is
// public (order table or the template itself); it returns the public ranges.
func fillPrompt(tmpl, desc string, public map[string]string) (string, [][2]int) {
	var b strings.Builder
	var spans [][2]int
	start := 0
	for len(tmpl) > 0 {
		i := strings.IndexByte(tmpl, '{')
		j := -1
		if i >= 0 {
			j = strings.IndexByte(tmpl[i:], '}')
		}
		if i < 0 || j < 0 {
			b.WriteString(tmpl)
			break
		}
		name := tmpl[i : i+j+1]
		b.WriteString(tmpl[:i])
		if name == "{description}" {
			if b.Len() > start {
				spans = append(spans, [2]int{start, b.Len()})
			}
			b.WriteString(desc)
			start = b.Len()
		} else if v, ok := public[name]; ok {
			b.WriteString(v)
		} else {
			b.WriteString(name)
		}
		tmpl = tmpl[i+j+1:]
	}
	if b.Len() > start {
		spans = append(spans, [2]int{start, b.Len()})
	}
	return b.String(), spans
}

// Memo is a scope-aware cache. The server installs one (WithMemo) so answers
// are kept per tenant, case, source version and policy version, and only for
// a caller bound to a trusted operation; without it the check keeps its own
// process-wide maps, which only offline evaluation uses.
type Memo interface {
	Get(ctx context.Context, key string) (any, bool)
	Put(ctx context.Context, key string, v any)
}

// WithMemo replaces the process-wide answer maps with m.
func (s *ScopeFirst) WithMemo(m Memo) *ScopeFirst {
	s.memo = m
	return s
}

func (s *ScopeFirst) getScreen(ctx context.Context, key string) ([]bool, bool) {
	if s.memo != nil {
		v, ok := s.memo.Get(ctx, "screen:"+key)
		out, isOut := v.([]bool)
		return out, ok && isOut
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.screens[key]
	return v, ok
}

func (s *ScopeFirst) putScreen(ctx context.Context, key string, v []bool) {
	if s.memo != nil {
		s.memo.Put(ctx, "screen:"+key, v)
		return
	}
	s.mu.Lock()
	if len(s.screens) >= scopeFirstCacheMax {
		s.screens = map[string][]bool{}
	}
	s.screens[key] = v
	s.mu.Unlock()
}

func (s *ScopeFirst) getRead(ctx context.Context, key string) (Reading, bool) {
	if s.memo != nil {
		v, ok := s.memo.Get(ctx, "read:"+key)
		out, isOut := v.(Reading)
		return out, ok && isOut
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.reads[key]
	return v, ok
}

func (s *ScopeFirst) putRead(ctx context.Context, key string, v Reading) {
	if s.memo != nil {
		s.memo.Put(ctx, "read:"+key, v)
		return
	}
	s.mu.Lock()
	if len(s.reads) >= scopeFirstCacheMax {
		s.reads = map[string]Reading{}
	}
	s.reads[key] = v
	s.mu.Unlock()
}

// NewScopeFirst returns a check that asks modelID of m.
func NewScopeFirst(m llm.Model, modelID string) (*ScopeFirst, error) {
	s := &ScopeFirst{model: m, modelID: modelID, storeTTL: DefaultStoreTTL, screens: map[string][]bool{}, reads: map[string]Reading{}}
	p := &s.prompts
	if err := json.Unmarshal(scopeFirstPromptsJSON, p); err != nil || p.Screen.Version != ScreenPromptVersion || p.Reader.Version != ScopeReaderPromptVersion ||
		p.Screen.System == "" || p.Screen.User == "" || p.Reader.System == "" || p.Reader.User == "" {
		return nil, fmt.Errorf("adcvd: scope-first prompts are not %s and %s", ScreenPromptVersion, ScopeReaderPromptVersion)
	}
	return s, nil
}

// SetStore keeps the screens and readings in st as well as in memory, so
// they outlive the process (#1077). The store key is a hash of the prompt
// version, the model and the question; no part text is in it. A store error
// is a miss: the model is asked and the answer still kept in memory. Call it
// before the check is used. The store is process-wide, so it is not used
// once a scope-aware memo is installed (WithMemo).
func (s *ScopeFirst) SetStore(st blob.Store) { s.store, s.storeScoped = st, false }

// SetScopedStore is SetStore for a store that is scoped by the operation
// bound to ctx. It is used under a scope-aware memo too, and answers a
// cache-only check after a memo miss. A store error (no operation, wrong
// purpose) is a miss.
func (s *ScopeFirst) SetScopedStore(st blob.Store) { s.store, s.storeScoped = st, true }

// scopeFirstStoreVersion changes when the stored form of an answer changes.
const scopeFirstStoreVersion = "2"

// DefaultStoreTTL is how long a stored answer is kept.
const DefaultStoreTTL = 30 * 24 * time.Hour

// SetStoreTTL sets how long a stored answer is kept; an older one misses and
// the model is asked again.
func (s *ScopeFirst) SetStoreTTL(d time.Duration) { s.storeTTL = d }

// storedAnswer is what the store holds: the answer and when it was saved.
type storedAnswer struct {
	At int64           `json:"at"`
	V  json.RawMessage `json:"v"`
}

func (s *ScopeFirst) storeKey(kind, prompt, key string) string {
	h := sha256.Sum256([]byte(scopeFirstStoreVersion + "\x00" + prompt + "\x00" + s.modelID + "\x00" + key))
	return "adcvd-" + kind + "-" + hex.EncodeToString(h[:])
}

func (s *ScopeFirst) screenStoreKey(key string) string {
	return s.storeKey("screen", ScreenPromptVersion, key)
}

func (s *ScopeFirst) readKey(key string) string {
	return s.storeKey("read", ScopeReaderPromptVersion, key)
}

// usable reports whether the store may be used: a scoped store always, an
// unscoped one only without a scope-aware memo.
func (s *ScopeFirst) usable() bool {
	return s.store != nil && (s.storeScoped || s.memo == nil)
}

func (s *ScopeFirst) load(ctx context.Context, key string, v any) bool {
	if !s.usable() {
		return false
	}
	b, ok, err := s.store.Get(ctx, key)
	if err != nil || !ok {
		return false
	}
	var w storedAnswer
	if json.Unmarshal(b, &w) != nil || len(w.V) == 0 {
		return false
	}
	if age := s.clock().Sub(time.Unix(w.At, 0)); age > s.storeTTL || age < -time.Minute {
		return false
	}
	return json.Unmarshal(w.V, v) == nil
}

func (s *ScopeFirst) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *ScopeFirst) save(ctx context.Context, key string, v any) {
	if !s.usable() {
		return
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	if b, err := json.Marshal(storedAnswer{At: s.clock().Unix(), V: raw}); err == nil {
		_ = s.store.Put(ctx, key, b) // best effort: memory still holds it
	}
}

// storedReading is the stored form of a Reading.
type storedReading struct {
	Verdict Verdict `json:"verdict"`
	Lean    string  `json:"lean,omitempty"`
	Quote   string  `json:"quote,omitempty"`
	Reason  string  `json:"reason,omitempty"`
}

// screened returns a kept screen for the pool, from memory or the store,
// with no model call.
func (s *ScopeFirst) screened(ctx context.Context, desc string, pool []PoolEntry) ([]bool, bool) {
	key := screenKey(desc, pool)
	if v, ok := s.getScreen(ctx, key); ok {
		return v, true
	}
	var st []bool
	if !s.load(ctx, s.screenStoreKey(key), &st) || len(st) != len(pool) {
		return nil, false
	}
	s.putScreen(ctx, key, st)
	return st, true
}

// read returns a kept reading, from memory or the store, with no model call.
func (s *ScopeFirst) read(ctx context.Context, desc string, c Candidate) (Reading, bool) {
	key := PairKey(Order{Product: c.Product, Country: c.Country, ScopeText: c.Scope}, desc)
	if v, ok := s.getRead(ctx, key); ok {
		return v, true
	}
	var st storedReading
	if !s.load(ctx, s.readKey(key), &st) {
		return Reading{}, false
	}
	switch st.Verdict {
	case VerdictIn, VerdictOut, VerdictUnclear:
	default:
		return Reading{}, false
	}
	if st.Lean != "" && st.Lean != "in" && st.Lean != "out" {
		return Reading{}, false
	}
	v := Reading(st)
	s.putRead(ctx, key, v)
	return v, true
}

// Model is the model the check asks.
func (s *ScopeFirst) Model() string { return s.modelID }

func (s *ScopeFirst) ask(ctx context.Context, system, user string, public [][2]int) (llm.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, scopeCallTimeout)
	defer cancel()
	req := llm.Request{Model: s.modelID, System: system, Messages: []llm.Message{{Role: llm.RoleUser, Content: user}}, MaxOutputTokens: 700}
	if s.bind != nil && len(public) > 0 {
		var err error
		if ctx, err = s.bind(ctx, req, public); err != nil {
			return llm.Response{}, err
		}
	}
	return s.model.Generate(ctx, req)
}

func scopeFirstPart(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func screenKey(desc string, pool []PoolEntry) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s", ScreenPromptVersion, desc)
	for _, e := range pool {
		fmt.Fprintf(h, "\x00%s\x00%v", PairKey(Order{Product: e.Product, Country: e.Country, ScopeText: e.Scope}, desc), e.HTSMatch)
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// screenList is the numbered list of orders the name screen is shown.
func screenList(pool []PoolEntry) string {
	var b strings.Builder
	for i, e := range pool {
		if i > 0 {
			b.WriteString("\n")
		}
		flag := ""
		if e.HTSMatch {
			flag = " [its listed HTS numbers include the product's code]"
		}
		fmt.Fprintf(&b, "%d. %s (%s)%s\n   %s", i+1, e.Product, strings.Join(e.Cases, " / "), flag, scopeFirstPart(strings.Join(strings.Fields(e.Scope), " "), screenScopeChars))
	}
	return b.String()
}

// Screen returns, for each order of the pool, whether the name screen lets
// it through to the reader. Every order the screen does not list is dropped.
func (s *ScopeFirst) Screen(ctx context.Context, desc string, pool []PoolEntry) ([]bool, error) {
	if v, ok := s.screened(ctx, desc, pool); ok {
		return v, nil
	}
	key := screenKey(desc, pool)
	user, public := fillPrompt(s.prompts.Screen.User, desc, map[string]string{"{country}": pool[0].Country, "{facts}": "", "{orders}": screenList(pool)})
	resp, err := s.ask(ctx, s.prompts.Screen.System, user, public)
	if err != nil {
		return nil, err
	}
	var a struct {
		Possible []json.RawMessage `json:"possible"`
	}
	if err := resp.DecodeJSON(&a); err != nil {
		return nil, err
	}
	out := make([]bool, len(pool))
	for _, raw := range a.Possible {
		var n float64
		if json.Unmarshal(raw, &n) != nil {
			var str string
			if json.Unmarshal(raw, &str) != nil {
				continue
			}
			f, err := strconv.ParseFloat(strings.TrimSpace(str), 64)
			if err != nil {
				continue
			}
			n = f
		}
		if i := int(n); float64(i) == n && i >= 1 && i <= len(pool) {
			out[i-1] = true
		}
	}
	s.putScreen(ctx, key, out)
	s.save(ctx, s.screenStoreKey(key), out)
	return out, nil
}

// Read has the reader read one order group's written scope against the part.
func (s *ScopeFirst) Read(ctx context.Context, desc string, c Candidate) (Reading, error) {
	if v, ok := s.read(ctx, desc, c); ok {
		return v, nil
	}
	key := PairKey(Order{Product: c.Product, Country: c.Country, ScopeText: c.Scope}, desc)
	user, public := fillPrompt(s.prompts.Reader.User, desc, map[string]string{"{product}": c.Product, "{country}": c.Country, "{scope}": scopeFirstPart(c.Scope, scopeFirstScopeLen)})
	resp, err := s.ask(ctx, s.prompts.Reader.System, user, public)
	if err != nil {
		return Reading{}, err
	}
	var a struct {
		Verdict string `json:"verdict"`
		Lean    string `json:"lean"`
		Quote   string `json:"quote"`
		Reason  string `json:"reason"`
	}
	if err := resp.DecodeJSON(&a); err != nil {
		return Reading{}, err
	}
	v := Reading{Quote: clip(a.Quote, 400), Reason: clip(a.Reason, 400)}
	switch Verdict(strings.ToLower(strings.TrimSpace(a.Verdict))) {
	case VerdictIn:
		v.Verdict = VerdictIn
	case VerdictOut:
		v.Verdict = VerdictOut
	default:
		v.Verdict = VerdictUnclear
	}
	if l := strings.ToLower(strings.TrimSpace(a.Lean)); l == "in" || l == "out" {
		v.Lean = l
	}
	s.putRead(ctx, key, v)
	s.save(ctx, s.readKey(key), storedReading(v))
	return v, nil
}

// ScopeFirstLimits says what the scope-first check cannot see.
func ScopeFirstLimits(snapshot string) []string {
	return []string{
		"The orders are those open to review in the twelve months to " + snapshot + ", read from the newest Commerce notice that carries each scope, appendices included. A newer order, revocation or scope change is not in the list.",
		"A model proposes the orders by the part's name and reads each one's written scope against it. It sees only what the name says: a scope that turns on material, size, process or use the name does not state is often unsettled. It can be wrong, and agreement between models is not Commerce's decision.",
		"Measured on everyday imports, the check flagged rightly on cases careful readers agree on; on cases where they disagree (a part near the edge of a scope) it flags few and a person must decide.",
		"Goods finished in a third country from parts of an ordered country can be within an order's scope (circumvention) and are not seen here.",
		"Possible exposure is not a finding that duties are owed, and no match is not a finding that they are not. The written scope governs; ask a customs broker or Commerce for a scope ruling.",
	}
}

// ScopeFirstNotice is shown with every scope-first result.
const ScopeFirstNotice = "Screening only. A model read the written scope of each order that could cover a part against the part's name; the written scope governs, and only the U.S. Department of Commerce decides whether a product is within it. This does not change the origin answer or any duty figure."

// callBudget caps the model calls of a request. A cache-only budget allows
// none and instead answers from the scope-aware memo.
type callBudget struct {
	left      int64
	cacheOnly bool
}

var errNotCached = errors.New("adcvd: not in the scope-aware memo")

// cachedScreen is Screen from the scope-aware memo, then a scoped store: never
// the model and never the process-wide maps or an unscoped store.
func (s *ScopeFirst) cachedScreen(ctx context.Context, desc string, pool []PoolEntry) ([]bool, error) {
	if s.memo != nil {
		if v, ok := s.getScreen(ctx, screenKey(desc, pool)); ok {
			return v, nil
		}
		if s.storeScoped {
			if v, ok := s.screened(ctx, desc, pool); ok {
				return v, nil
			}
		}
	}
	return nil, errNotCached
}

// cachedRead is Read from the scope-aware memo, then a scoped store.
func (s *ScopeFirst) cachedRead(ctx context.Context, desc string, c Candidate) (Reading, error) {
	if s.memo != nil {
		if v, ok := s.getRead(ctx, PairKey(Order{Product: c.Product, Country: c.Country, ScopeText: c.Scope}, desc)); ok {
			return v, nil
		}
		if s.storeScoped {
			if v, ok := s.read(ctx, desc, c); ok {
				return v, nil
			}
		}
	}
	return Reading{}, errNotCached
}

func (b *callBudget) take() bool { return atomic.AddInt64(&b.left, -1) >= 0 }

// CheckScopeFirst screens each part by the scope-first method of D959. A
// part needs a name (the description the reader sees) and an origin; its
// HTS code is only a hint to the retrieval and never removes an order.
func (t *Table) CheckScopeFirst(in Input, sf *ScopeFirst) Result {
	return t.CheckScopeFirstCtx(context.Background(), in, sf, ScopeFirstMaxCalls)
}

// CheckScopeFirstCtx is CheckScopeFirst with a context (a part whose calls
// run past it is not checked) and a cap on the model calls of the request.
func (t *Table) CheckScopeFirstCtx(ctx context.Context, in Input, sf *ScopeFirst, maxCalls int) Result {
	return t.checkScopeFirst(ctx, in, sf, &callBudget{left: int64(maxCalls)})
}

// CheckScopeFirstCachedCtx answers from the scope-aware memo bound to ctx and
// asks the model nothing: a part whose screen or readings are not all in the
// memo is not checked. Without a memo (the process-wide maps) nothing is
// answered.
func (t *Table) CheckScopeFirstCachedCtx(ctx context.Context, in Input, sf *ScopeFirst) Result {
	return t.checkScopeFirst(ctx, in, sf, &callBudget{cacheOnly: true})
}

func (t *Table) checkScopeFirst(ctx context.Context, in Input, sf *ScopeFirst, budget *callBudget) Result {
	res := Result{Snapshot: t.snapshot, Fetched: t.fetched, Orders: len(t.orders), Notice: ScopeFirstNotice, Limits: ScopeFirstLimits(t.snapshot), Parts: make([]PartResult, len(in.Parts))}
	var wg sync.WaitGroup
	sem := make(chan struct{}, readerParallel)
	for i, p := range in.Parts {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			res.Parts[i] = t.scopeFirstPart(ctx, p, sf, budget)
		}()
	}
	wg.Wait()
	return res
}

func (t *Table) scopeFirstMatch(c Candidate, rd Reading) Match {
	m := Match{Cases: c.Cases, Types: c.Types, Country: c.Country, Product: c.Product, ScopeClause: rd.Quote}
	if o, ok := t.orderOf(c.Cases[0]); ok {
		m.OrderDate, m.Source = o.OrderDate, o.ScopeNotice
	}
	if rd.Verdict == VerdictIn {
		m.Reading = "in"
	} else {
		m.Reading = "unclear"
		m.Why = rd.Reason
	}
	return m
}

func (t *Table) scopeFirstPart(ctx context.Context, p Part, sf *ScopeFirst, budget *callBudget) PartResult {
	r := PartResult{Name: p.Name, HTS: strings.TrimSpace(p.HTS), Origin: strings.TrimSpace(p.Origin)}
	desc := clip(p.Name, scopeFirstDescLen)
	switch {
	case desc == "":
		r.Status, r.Reason = StatusNotChecked, "No part name or description given: the check reads each order's written scope against it."
		return r
	case r.Origin == "":
		r.Status, r.Reason = StatusNotChecked, "No country of origin given for this part."
		return r
	case !t.HasCountry(r.Origin):
		r.Status, r.Reason = StatusNone, "No active order covers products made in this country."
		return r
	}
	pool := t.Pool(Query{Description: desc, Country: r.Origin, HTS: r.HTS}, ScopeFirstK)
	if len(pool) == 0 {
		r.Status, r.Reason = StatusNone, "No active order for this country names or describes a product word of this part."
		return r
	}
	notRead := func(why string) PartResult {
		r.Status, r.Reason = StatusNotChecked, why
		return r
	}
	screen, read := sf.Screen, sf.Read
	if budget.cacheOnly {
		screen, read = sf.cachedScreen, sf.cachedRead
	}
	// A kept answer costs no model call, so it is served past the cap. A
	// cache-only check reads the scope-aware memo alone.
	keep, ok := []bool(nil), false
	if !budget.cacheOnly {
		keep, ok = sf.screened(ctx, desc, pool)
	}
	if !ok {
		if !budget.cacheOnly && !budget.take() {
			return notRead("The request asked for more model reads than one request allows; check this part in a request of its own.")
		}
		var err error
		if keep, err = screen(ctx, desc, pool); err != nil {
			return notRead("The scope reader did not answer; try again.")
		}
	}
	type job struct {
		i  int
		rd Reading
		ok bool
	}
	var jobs []*job
	for i, e := range pool {
		if keep[i] && e.Rank >= 1 && e.Rank <= ScopeFirstK {
			jobs = append(jobs, &job{i: i})
		}
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, scopeFirstReaders)
	for _, j := range jobs {
		if !budget.cacheOnly {
			if rd, ok := sf.read(ctx, desc, pool[j.i].Candidate); ok {
				j.rd, j.ok = rd, true
				continue
			}
		}
		if !budget.cacheOnly && !budget.take() {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if rd, err := read(ctx, desc, pool[j.i].Candidate); err == nil {
				j.rd, j.ok = rd, true
			}
		}()
	}
	wg.Wait()
	var review []Match
	unread := 0
	for _, j := range jobs {
		switch {
		case !j.ok:
			unread++
		case j.rd.Flag():
			r.Matches = append(r.Matches, t.scopeFirstMatch(pool[j.i].Candidate, j.rd))
		case j.rd.Verdict == VerdictUnclear:
			review = append(review, t.scopeFirstMatch(pool[j.i].Candidate, j.rd))
		}
	}
	r.Review = review
	switch {
	case len(r.Matches) > 0:
		r.Status = StatusPossible
		r.Reason = fmt.Sprintf("%d active order(s) whose written scope may cover this part; the written scope governs.", len(r.Matches))
		if n := countUnclear(r.Matches); n > 0 {
			r.Reason += fmt.Sprintf(" For %d of them the reader could not settle it from the part's name: a person must check.", n)
		}
	case len(review) > 0:
		r.Status = StatusPerson
		r.Reason = fmt.Sprintf("The reader could not settle %d active order(s) from the part's name and leaned away from them; a person must check the written scope.", len(review))
	case unread > 0:
		return notRead("The scope reader did not answer for every order it was asked about; try again.")
	default:
		r.Status = StatusNone
		r.Reason = "No active order's written scope, read against this part's name, may cover it."
	}
	if unread > 0 && r.Status != StatusNotChecked {
		r.Unread = unread
		r.Reason += fmt.Sprintf(" The reader did not answer for %d order(s).", unread)
	}
	return r
}

func countUnclear(ms []Match) int {
	n := 0
	for _, m := range ms {
		if m.Reading == "unclear" {
			n++
		}
	}
	return n
}
