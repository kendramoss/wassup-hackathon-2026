package planner

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/blob"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/nearmiss"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/verifier"
)

// Predictor predicts origin for a case (engine.Engine).
type Predictor interface {
	Predict(ctx context.Context, c domain.Case) (engine.Result, error)
}

// Checker verifies a move against precedent (verifier.Verifier).
type Checker interface {
	Verify(ctx context.Context, t verifier.Task) (verifier.Result, error)
}

// Options configures the planner.
type Options struct {
	// PlanConfidence is the minimum verifier confidence for a plan to be shown.
	PlanConfidence float64
	// Concurrency limits parallel model calls.
	Concurrency int
	// NearMiss, when set, explains the closest moves whose check is at least
	// NearMissFloor but under PlanConfidence: at most NearMissMax per search
	// (D81). Advice only; nil (the default) adds nothing.
	NearMiss      nearmiss.Adviser
	NearMissFloor float64
	NearMissMax   int
	// MaxMoves caps the moves searched; three-group moves are added only
	// while the total stays within it (D84). 0 searches singles and pairs.
	MaxMoves int
	// FollowAdvice, with NearMiss, searches one more move per search: the
	// advised near miss plus the groups its advice names (D85). Mapper is
	// the fallback when no group name, operation or component in the advice
	// matches; nil means no fallback.
	FollowAdvice bool
	Mapper       GroupMapper

	// ClearMargin is how far above PlanConfidence a check must be, with no
	// counter-ruling, for a shown plan to rank in the clear-margin tier
	// (D340, D341). 0 means DefaultClearMargin.
	ClearMargin float64

	// Engines are the regime engines a search uses instead of the general
	// engine when Request.Regime names one (D540): the Part 102 engine for
	// cases routed to usmca_part102. A regime with no entry, or a request
	// with no regime, uses the general engine. One search uses one engine.
	Engines map[string]Predictor

	// CodesInFacts are the regimes whose plan searches state the product's
	// own tariff codes in the facts the engine reads (ClassificationNote):
	// the Part 102 engine applies the 102.20 shifts to them (D602).
	CodesInFacts map[string]bool

	// Panel and MaxInFlight tell Estimate how the server's checker and model
	// gate are set up (VERIFIER_PANEL, LLM_MAX_IN_FLIGHT; D83, D79, D87).
	// Plan does not read them.
	Panel       bool
	MaxInFlight int
}

// GroupMapper names the template groups a piece of advice asks to move
// (nearmiss.Mapper), for when the text names none of them literally.
type GroupMapper interface {
	MapGroups(ctx context.Context, advice string, groups []domain.OperationGroup) ([]string, llm.Usage, error)
}

// DefaultClearMargin is the margin chosen on development rows by the D340
// rule (D341): a check at least 0.01 above the bar, with no counter-ruling,
// held on every repeat development run.
const DefaultClearMargin = 0.01

// DefaultMaxMoves is PLAN_MAX_MOVES' default (D84).
const DefaultMaxMoves = 12

// Near-miss defaults (D81).
const (
	DefaultNearMissFloor = 0.85
	DefaultNearMissMax   = 2
)

// Event kinds, in order: started, baseline (any time before done),
// move_started and move_done once per move, done.
const (
	EventStarted     = "started"
	EventBaseline    = "baseline"
	EventMoveStarted = "move_started"
	EventMoveDone    = "move_done"
	EventDone        = "done"
)

// Event is one step of a plan search, for progress display.
type Event struct {
	Kind   string       `json:"kind"`
	Target string       `json:"target,omitempty"` // started
	Moves  []MoveRef    `json:"moves,omitempty"`  // started: every move to be searched
	Move   string       `json:"key,omitempty"`    // move_started, move_done
	Plan   *domain.Plan `json:"plan,omitempty"`   // baseline, move_done (economics filled in)
	Result *Result      `json:"result,omitempty"` // done
	Done   int          `json:"done"`             // moves finished
	Total  int          `json:"total"`            // moves searched
}

// MoveRef names a move before it is searched.
type MoveRef struct {
	Key         string      `json:"key"`
	Description string      `json:"description"`
	Move        domain.Move `json:"move"`
}

// Planner searches operation-group moves.
type Planner struct {
	templates map[string]Template
	engine    Predictor
	verifier  Checker
	opts      Options
}

// New returns a planner.
func New(templates map[string]Template, e Predictor, v Checker, opts Options) *Planner {
	if opts.Concurrency < 1 {
		opts.Concurrency = 1
	}
	if opts.NearMissFloor <= 0 {
		opts.NearMissFloor = DefaultNearMissFloor
	}
	if opts.NearMissMax <= 0 {
		opts.NearMissMax = DefaultNearMissMax
	}
	if opts.ClearMargin <= 0 {
		opts.ClearMargin = DefaultClearMargin
	}
	return &Planner{templates: templates, engine: e, verifier: v, opts: opts}
}

// render is the facts for product v, rendered once for each reader (D640).
// plain is Render: the facts the precedent check, near-miss advice and the
// broker draft read (VariantFacts). engine is the facts the engine reads:
// plain, and the product's codes when req's regime states them
// (Options.CodesInFacts, D602). D600 to D602 measured the codes paragraph
// on the engine only, so no other reader gets it.
func (p *Planner) render(req Request, v domain.Product, tm Template, groups ...string) (engine, plain string) {
	plain = Render(v, tm, groups...)
	engine = plain
	if req.Regime != "" && p.opts.CodesInFacts[req.Regime] {
		engine += ClassificationNote(v)
	}
	return engine, plain
}

// engineFor is the engine that predicts every move of a search on req: the
// engine of req's regime when the planner has one (D540), else the general
// engine.
func (p *Planner) engineFor(req Request) Predictor {
	if e, ok := p.opts.Engines[req.Regime]; ok && e != nil && req.Regime != "" {
		return e
	}
	return p.engine
}

// Result is a full plan search.
type Result struct {
	CaseID   string      `json:"case_id"`
	Target   string      `json:"target"`
	Family   string      `json:"family"`
	Baseline domain.Plan `json:"baseline"`
	// CurrentOrigin is CBP's holding for the current setup when the user gave
	// it; Baseline.Prediction is the engine's own view, shown alongside.
	CurrentOrigin *KnownOrigin      `json:"current_origin,omitempty"`
	Plans         []domain.Plan     `json:"plans"`    // shown: precedent-supported, best-ranked first
	Rejected      []domain.Plan     `json:"rejected"` // greyed out, with the reason
	Backtest      *Backtest         `json:"backtest,omitempty"`
	Stats         Stats             `json:"stats"`
	Illustrative  bool              `json:"economics_illustrative"`
	DutyNote      string            `json:"duty_rates_note,omitempty"`
	Templates     map[string]string `json:"template_versions"`
	// Objective and EconomicsBasis are present only in operations mode (#281).
	// Objective says what the ranking means; EconomicsBasis is the hash of the
	// raw money the search was priced from, stamped by the caller (it holds the
	// raw economics; the planner sees the priced copy) so a reader can tell a
	// stored result from other money.
	Objective      *Objective `json:"objective,omitempty"`
	EconomicsBasis string     `json:"economics_basis,omitempty"`
	// Ranking says how shown plans were ordered (D341). Absent on results
	// stored before it, which were ranked by net alone.
	Ranking *Ranking `json:"ranking,omitempty"`
}

// Ranking is the rule shown plans were ordered by.
type Ranking struct {
	Rule string `json:"rule"`
	// Bar is the plan bar; ClearFrom is the lowest check in the clear-margin
	// tier (bar plus margin).
	Bar       float64 `json:"bar"`
	ClearFrom float64 `json:"clear_from"`
}

// RankingRule names the D341 order.
const RankingRule = "tier_then_net"

// Backtest compares the best plan with a real change.
type Backtest struct {
	Source         string   `json:"source"`
	PlanMoves      string   `json:"plan"`
	ActualMoved    []string `json:"actual_moved"`
	MovedByPlan    []string `json:"moved_by_plan"`
	NotMovedByPlan []string `json:"in_actual_change_not_in_plan"`
	// AlreadyInTarget: parts the later ruling lists as moved that were already
	// made in the target before the change; they are left out of ActualMoved.
	AlreadyInTarget []string `json:"already_in_target,omitempty"`
	// AlsoMovesKept: parts the real change kept in the old country (the
	// ruling's words) that the plan moves anyway (D310).
	AlsoMovesKept []string `json:"plan_also_moves_kept,omitempty"`
}

// Stats is the full-plan cost: every model call, tokens and wall time.
type Stats struct {
	MovesSearched  int     `json:"moves_searched"`
	EngineCalls    int     `json:"engine_calls"`
	VerifierRuns   int     `json:"verifier_runs"`
	VerifierCached int     `json:"verifier_cached"` // verdicts reused from the verifier cache
	VerifierModel  int     `json:"verifier_model_calls"`
	ToolCalls      int     `json:"verifier_tool_calls"`
	InputTokens    int     `json:"input_tokens"`
	OutputTokens   int     `json:"output_tokens"`
	EngineInTok    int     `json:"engine_input_tokens"`
	EngineOutTok   int     `json:"engine_output_tokens"`
	VerifierInTok  int     `json:"verifier_input_tokens"`
	VerifierOutTok int     `json:"verifier_output_tokens"`
	NearMissCalls  int     `json:"near_miss_calls,omitempty"` // advice model calls made (cached answers not counted)
	NearMissInTok  int     `json:"near_miss_input_tokens,omitempty"`
	NearMissOutTok int     `json:"near_miss_output_tokens,omitempty"`
	AdviceFollowed int     `json:"advice_followed,omitempty"` // moves added from near-miss advice (D85)
	WallSeconds    float64 `json:"wall_seconds"`
}

// ErrUnknownFamily means no template exists for the request's family.
var ErrUnknownFamily = errors.New("planner: unknown product family")

// Plan runs the search. The baseline (current setup) is predicted first;
// every enumerated move is rendered and predicted; moves predicted to reach
// the target are verified; shown plans are precedent-supported with verifier
// confidence ≥ PlanConfidence, ranked by duty effect minus added cost.
func (p *Planner) Plan(ctx context.Context, req Request) (Result, error) {
	return p.PlanWithProgress(ctx, req, nil)
}

// PlanWithProgress is Plan, calling progress (if not nil) after each step.
// Calls are serialised; progress must not block for long.
func (p *Planner) PlanWithProgress(ctx context.Context, req Request, progress func(Event)) (Result, error) {
	ctx = blob.WithOwner(ctx, req.CaseID) // cached entries made for this case are linked to it (#875)
	// One memo for this search only. Moves and panel views reuse a ruling
	// they already read; the next case gets a new context and a new memo.
	ctx = verifier.WithRetrievalMemo(ctx)
	start := time.Now()
	if err := req.Validate(); err != nil {
		return Result{}, err
	}
	tm, ok := p.templates[req.Family]
	if !ok {
		return Result{}, fmt.Errorf("%w: %q", ErrUnknownFamily, req.Family)
	}
	target := domain.NormalizeCountry(req.Target)
	res := Result{CaseID: req.CaseID, Target: target, Family: req.Family,
		Plans: []domain.Plan{}, Rejected: []domain.Plan{},
		Illustrative: req.Economics.Illustrative, DutyNote: req.Economics.DutyRatesNote,
		Templates: map[string]string{tm.Family: tm.Version}}
	if req.Economics.Operations.Active() {
		res.Objective = newObjective()
	}
	var mu sync.Mutex
	addEngine := func(u llm.Usage) {
		mu.Lock()
		defer mu.Unlock()
		res.Stats.EngineCalls++
		res.Stats.EngineInTok += u.InputTokens
		res.Stats.EngineOutTok += u.OutputTokens
	}
	addVerifier := func(vr verifier.Result) {
		mu.Lock()
		defer mu.Unlock()
		res.Stats.VerifierRuns++
		if vr.Cached {
			res.Stats.VerifierCached++
		}
		res.Stats.VerifierModel += vr.ModelCalls
		res.Stats.ToolCalls += len(vr.Steps)
		res.Stats.VerifierInTok += vr.Usage.InputTokens
		res.Stats.VerifierOutTok += vr.Usage.OutputTokens
	}

	moves := EnumerateUpTo(req.Product, tm, target, req.Economics.GroupCosts, p.opts.MaxMoves)
	res.Stats.MovesSearched = len(moves)
	done, total := 0, len(moves)
	emit := func(e Event) { // callers hold mu
		if progress != nil {
			e.Done, e.Total = done, total
			progress(e)
		}
	}
	refs := make([]MoveRef, len(moves))
	for i, m := range moves {
		refs[i] = MoveRef{Key: m.Key(), Description: Describe(req.Product, tm, m), Move: m}
	}
	mu.Lock()
	emit(Event{Kind: EventStarted, Target: target, Moves: refs})
	mu.Unlock()

	var knownA, knownRuling string
	if k := req.CurrentOrigin; k != nil && k.Country != "" {
		knownA, knownRuling = domain.NormalizeCountry(k.Country), k.Ruling
		res.CurrentOrigin = &KnownOrigin{Country: knownA, Ruling: knownRuling}
	}
	// The baseline runs alongside the moves: they need its facts now and its
	// origin only for economics, which each move waits for when it finishes.
	baseEngineFacts, baseFacts := p.render(req, req.Product, tm)
	var baseErr error
	baseOrigin := ""
	baseReady := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(baseReady)
		r, err := p.engineFor(req).Predict(ctx, p.caseFor(req, "baseline", baseEngineFacts))
		if err != nil {
			baseErr = fmt.Errorf("planner: baseline: %w", err)
			return
		}
		addEngine(r.Usage)
		res.Baseline = domain.Plan{Move: domain.Move{}, Description: Describe(req.Product, tm, nil), VariantFacts: baseFacts, Prediction: r.Prediction}
		baseOrigin = r.Prediction.Origin
		if knownA != "" {
			baseOrigin = knownA
		}
		mu.Lock()
		b := res.Baseline
		emit(Event{Kind: EventBaseline, Plan: &b})
		mu.Unlock()
	}()

	plans := make([]domain.Plan, len(moves))
	sem := make(chan struct{}, p.opts.Concurrency)
	errs := make([]error, len(moves))
	// complete fills a move's economics once the baseline is known, stores
	// it and reports it.
	complete := func(i int, pl domain.Plan) {
		<-baseReady
		if baseErr == nil && pl.Prediction.Origin != "" { // no origin when the prediction failed (D88)
			applyMoney(req, tm, &pl, moves[i], baseOrigin) // demotes in operations mode, before move_done below
		}
		mu.Lock()
		defer mu.Unlock()
		plans[i] = pl
		done++
		emit(Event{Kind: EventMoveDone, Move: pl.Move.Key(), Plan: &pl})
	}
	for i, m := range moves {
		wg.Add(1)
		go func(i int, m domain.Move) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			mu.Lock()
			emit(Event{Kind: EventMoveStarted, Move: m.Key()})
			mu.Unlock()
			pl, err := p.check(ctx, req, tm, m, refs[i].Description, baseFacts, target, knownA, knownRuling, addEngine, addVerifier)
			if err != nil {
				errs[i] = err
				return
			}
			complete(i, pl)
		}(i, m)
	}
	wg.Wait()
	if err := errors.Join(append([]error{baseErr}, errs...)...); err != nil {
		return Result{}, err
	}
	for _, pl := range plans {
		if pl.Shown {
			res.Plans = append(res.Plans, pl)
		} else {
			res.Rejected = append(res.Rejected, pl)
		}
	}
	p.order(req, &res)
	if baseOrigin != target {
		b := res.Baseline
		b.RejectionReason = fmt.Sprintf("current setup: engine predicts origin %s", b.Prediction.Origin)
		b.RejectionKind = domain.RejectCurrentSetup
		if knownA != "" {
			b.RejectionReason = fmt.Sprintf("current setup: CBP held %s (%s); engine predicts %s", knownA, knownRuling, b.Prediction.Origin)
		}
		res.Rejected = append([]domain.Plan{b}, res.Rejected...)
	}
	p.adviseNearMisses(ctx, req, &res)
	if p.opts.FollowAdvice && p.opts.NearMiss != nil {
		if m, ok := p.followable(ctx, req, tm, target, moves, &res); ok {
			key := m.Key()
			mu.Lock()
			total++
			res.Stats.MovesSearched++
			emit(Event{Kind: EventMoveStarted, Move: key})
			mu.Unlock()
			pl, err := p.check(ctx, req, tm, m, Describe(req.Product, tm, m), baseFacts, target, knownA, knownRuling, addEngine, addVerifier)
			if err == nil { // a failed followed move leaves the search as it was
				pl.FromAdvice = true
				applyMoney(req, tm, &pl, m, baseOrigin)
				if pl.Shown {
					res.Plans = append(res.Plans, pl)
				} else {
					res.Rejected = append(res.Rejected, pl)
				}
				res.Stats.AdviceFollowed++
				p.order(req, &res)
				mu.Lock()
				done++
				emit(Event{Kind: EventMoveDone, Move: key, Plan: &pl})
				mu.Unlock()
			}
		}
	}
	if req.ActualChange != nil {
		res.Backtest = backtest(req, res.Plans)
	}
	res.Stats.InputTokens = res.Stats.EngineInTok + res.Stats.VerifierInTok + res.Stats.NearMissInTok
	res.Stats.OutputTokens = res.Stats.EngineOutTok + res.Stats.VerifierOutTok + res.Stats.NearMissOutTok
	res.Stats.WallSeconds = time.Since(start).Seconds()
	mu.Lock()
	r := res
	emit(Event{Kind: EventDone, Result: &r})
	mu.Unlock()
	return res, nil
}

// check predicts one move and, when the engine says it reaches the target,
// verifies it against precedent. Economics are filled in by the caller.
func (p *Planner) check(ctx context.Context, req Request, tm Template, m domain.Move, desc, baseFacts, target, knownA, knownRuling string,
	addEngine func(llm.Usage), addVerifier func(verifier.Result)) (domain.Plan, error) {
	variant := Apply(req.Product, m)
	engineFacts, facts := p.render(req, variant, tm, groupsOf(m)...)
	r, err := p.engineFor(req).Predict(ctx, p.caseFor(req, m.Key(), engineFacts))
	if err != nil {
		// A provider outage on one move leaves that move unchecked and the
		// rest of the search intact (D88). It is not cached, so a later
		// search predicts it again; the moves that finished are cached.
		if llm.Unavailable(err) && ctx.Err() == nil {
			return domain.Plan{Move: m, Description: desc, VariantFacts: facts,
				RejectionReason: "origin prediction failed: the model provider was unavailable; search again to retry this move",
				RejectionKind:   domain.RejectCheckFailed}, nil
		}
		return domain.Plan{}, fmt.Errorf("planner: move %s: %w", m.Key(), err)
	}
	addEngine(r.Usage)
	pl := domain.Plan{Move: m, Description: desc, VariantFacts: facts, Prediction: r.Prediction}
	if r.Prediction.Origin != target {
		pl.RejectionReason = fmt.Sprintf("engine predicts origin %s, not %s", r.Prediction.Origin, target)
		pl.RejectionKind = domain.RejectOtherOrigin
		return pl, nil
	}
	vr, err := p.verifier.Verify(ctx, verifier.Task{FactsA: baseFacts, FactsB: facts, Target: target, Before: req.Date.Time,
		Exclude: req.Exclude, KnownOriginA: knownA, KnownRulingA: knownRuling})
	addVerifier(vr)
	if err != nil {
		pl.RejectionReason = "precedent check failed: " + checkFailureText(err)
		pl.RejectionKind = domain.RejectCheckFailed
		return pl, nil
	}
	v := vr.Verdict
	pl.Verdict = &v
	switch {
	case !v.PrecedentSupported:
		pl.RejectionReason = "no earlier ruling found where CBP held this kind of change decisive"
		pl.RejectionKind = domain.RejectNoPrecedent
	case v.Confidence < p.opts.PlanConfidence:
		pl.RejectionReason = fmt.Sprintf("precedent-supported but verifier confidence %.2f is below %.2f", v.Confidence, p.opts.PlanConfidence)
		pl.RejectionKind = domain.RejectBelowConfidence
	default:
		pl.Shown = true
	}
	return pl, nil
}

// order ranks shown plans by tier, then net (D340, D341): plans whose check
// clears the bar by the clear margin with no counter-ruling first, then the
// plans at the bar, each by net (best first). It marks the smallest supported
// move when two or more are shown. Rejected ones go closest call first:
// precedent-supported but below the confidence bar (best net first), then
// other verified moves, then moves the engine says miss the target. The
// current setup, when present, stays first.
func (p *Planner) order(req Request, res *Result) {
	clearFrom := math.Round((p.opts.PlanConfidence+p.opts.ClearMargin)*100) / 100
	res.Ranking = &Ranking{Rule: RankingRule, Bar: p.opts.PlanConfidence, ClearFrom: clearFrom}
	for i := range res.Plans {
		pl := &res.Plans[i]
		pl.Tier = TierOf(*pl, clearFrom)
		pl.PartsMoved = PartsMoved(req.Product, pl.Move)
		pl.SmallestSupported = false
	}
	if res.Objective != nil { // operations mode (#281): its own comparator
		orderOps(res)
	} else {
		sort.SliceStable(res.Plans, func(i, j int) bool {
			a, b := res.Plans[i], res.Plans[j]
			if a.Tier != b.Tier {
				return a.Tier == domain.TierClearMargin
			}
			return a.NetYear > b.NetYear
		})
		rank := map[domain.RejectionKind]int{domain.RejectCurrentSetup: -1, domain.RejectBelowConfidence: 0, domain.RejectNoPrecedent: 1, domain.RejectCheckFailed: 2, domain.RejectOtherOrigin: 3}
		sort.SliceStable(res.Rejected, func(i, j int) bool {
			a, b := res.Rejected[i], res.Rejected[j]
			if rank[a.RejectionKind] != rank[b.RejectionKind] {
				return rank[a.RejectionKind] < rank[b.RejectionKind]
			}
			if a.RejectionKind == domain.RejectBelowConfidence {
				return a.NetYear > b.NetYear
			}
			return false
		})
	}
	if i := SmallestSupported(res.Plans); i >= 0 {
		res.Plans[i].SmallestSupported = true
	}
}

// TierOf is a shown plan's tier: clear margin when its check is at least
// clearFrom and names no counter-ruling, at the bar otherwise.
func TierOf(pl domain.Plan, clearFrom float64) domain.PlanTier {
	if v := pl.Verdict; v != nil && v.Confidence >= clearFrom-1e-9 && v.CounterRuling == "" {
		return domain.TierClearMargin
	}
	return domain.TierAtBar
}

// PartsMoved counts the product's components whose country the move changes.
func PartsMoved(p domain.Product, m domain.Move) int {
	n := 0
	for i, c := range Apply(p, m).Components {
		if c.MadeIn != p.Components[i].MadeIn {
			n++
		}
	}
	return n
}

// SmallestSupported is the index of the ranked shown plan that moves the
// fewest parts, or -1 when fewer than two are shown. Ties go to the higher
// check, then the higher net, then the earlier rank (D340).
func SmallestSupported(plans []domain.Plan) int {
	if len(plans) < 2 {
		return -1
	}
	conf := func(pl domain.Plan) float64 {
		if pl.Verdict == nil {
			return 0
		}
		return pl.Verdict.Confidence
	}
	best := 0
	for i := 1; i < len(plans); i++ {
		a, b := plans[i], plans[best]
		switch {
		case a.PartsMoved != b.PartsMoved:
			if a.PartsMoved < b.PartsMoved {
				best = i
			}
		case conf(a) != conf(b):
			if conf(a) > conf(b) {
				best = i
			}
		case a.NetYear > b.NetYear:
			best = i
		}
	}
	return best
}

// adviseNearMisses adds near-miss advice to the closest below-bar moves:
// highest check first (ties keep list order), check at least NearMissFloor,
// at most NearMissMax. A failed advice call leaves that move without advice;
// it never fails the search or changes a verdict.
func (p *Planner) adviseNearMisses(ctx context.Context, req Request, res *Result) {
	if p.opts.NearMiss == nil {
		return
	}
	var idx []int
	for i, pl := range res.Rejected {
		if pl.RejectionKind == domain.RejectBelowConfidence && pl.Verdict != nil &&
			pl.Verdict.Confidence >= p.opts.NearMissFloor && pl.Verdict.Confidence < p.opts.PlanConfidence &&
			domain.ValidRulingID(pl.Verdict.SupportingRuling) {
			idx = append(idx, i)
		}
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return res.Rejected[idx[a]].Verdict.Confidence > res.Rejected[idx[b]].Verdict.Confidence
	})
	if len(idx) > p.opts.NearMissMax {
		idx = idx[:p.opts.NearMissMax]
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, i := range idx {
		wg.Add(1)
		go func(pl *domain.Plan) {
			defer wg.Done()
			n, err := p.opts.NearMiss.Advise(ctx, nearmiss.Task{Facts: pl.VariantFacts, Ruling: pl.Verdict.SupportingRuling,
				Before: req.Date.Time, Exclude: req.Exclude})
			if err != nil {
				return
			}
			pl.NearMiss = &n
			if !n.Trace.Cached {
				mu.Lock()
				res.Stats.NearMissCalls++
				res.Stats.NearMissInTok += n.Trace.InputTokens
				res.Stats.NearMissOutTok += n.Trace.OutputTokens
				mu.Unlock()
			}
		}(&res.Rejected[i])
	}
	wg.Wait()
}

func (p *Planner) caseFor(req Request, key, facts string) domain.Case {
	return domain.Case{ID: req.CaseID + "/" + key, Date: req.Date.Time, Facts: facts, Exclude: req.Exclude}
}

// economics returns the annual duty effect of the origin change and the
// annual added cost of the move, from the user's inputs. priced says the
// money could be worked out: an annual import value and a rate for both
// origins. With no group costs at all it is the supported no-cost mode and
// duty alone prices it. When group costs were entered, a moved group needs one
// current plant (#716: a split group leaves the move unpriced); a group with no
// cost given at its current or its new plant adds nothing to the added cost
// and is listed in notGiven (#1319), so a parts list that only carries today's
// costs still shows the duty side instead of no figure at all.
func economics(req Request, m domain.Move, fromOrigin, toOrigin string) (dutyEffect, addedCost float64, priced bool, notGiven []string) {
	e := req.Economics
	if r1, ok1 := e.DutyRate(fromOrigin); ok1 {
		if r2, ok2 := e.DutyRate(toOrigin); ok2 {
			dutyEffect = e.AnnualImportValueUSD * (r1 - r2)
			priced = e.AnnualImportValueUSD > 0
		}
	}
	for _, gm := range m {
		from, ok := moneyBaselinePlant(req.Product, gm.Group)
		if !ok { // unknown or ambiguous baseline: no figure, order-independent (#716)
			if len(e.GroupCosts) > 0 {
				priced = false
			}
			continue
		}
		if len(e.GroupCosts) == 0 {
			continue
		}
		costs := e.GroupCosts[gm.Group]
		fromCost, haveFrom := costs[from.ID]
		toCost, haveTo := costs[gm.ToPlant]
		if !haveFrom || !haveTo {
			notGiven = append(notGiven, gm.Group)
			continue
		}
		addedCost += toCost - fromCost
	}
	if !priced {
		notGiven = nil
	}
	return math.Round(dutyEffect*100) / 100, math.Round(addedCost*100) / 100, priced, notGiven
}

func backtest(req Request, plans []domain.Plan) *Backtest {
	a := req.ActualChange
	already := map[string]bool{}
	for _, n := range a.AlreadyInTarget {
		already[n] = true
	}
	bt := &Backtest{Source: a.Source, AlreadyInTarget: a.AlreadyInTarget}
	for _, n := range a.MovedComponents {
		if !already[n] {
			bt.ActualMoved = append(bt.ActualMoved, n)
		}
	}
	if len(plans) == 0 {
		bt.PlanMoves = "no precedent-supported plan"
		bt.NotMovedByPlan = bt.ActualMoved
		return bt
	}
	best := plans[0]
	bt.PlanMoves = best.Description
	moved := map[string]bool{}
	for _, c := range Apply(req.Product, best.Move).Components {
		for _, orig := range req.Product.Components {
			if orig.Name == c.Name && orig.MadeIn != c.MadeIn {
				moved[c.Name] = true
			}
		}
	}
	for _, name := range bt.ActualMoved {
		if moved[name] {
			bt.MovedByPlan = append(bt.MovedByPlan, name)
		} else {
			bt.NotMovedByPlan = append(bt.NotMovedByPlan, name)
		}
	}
	for _, word := range a.StillImported {
		if part, ok := a.KeptPart(req.Product, word); ok && moved[part] {
			bt.AlsoMovesKept = append(bt.AlsoMovesKept, word)
		}
	}
	return bt
}

func groupsOf(m domain.Move) []string {
	out := make([]string, len(m))
	for i, gm := range m {
		out[i] = gm.Group
	}
	return out
}

// checkFailureText is the phrase stored (and shown) when the precedent check
// could not run. It is chosen by the KIND of failure and never contains the
// upstream error text, which can echo the facts, a supplier name or a store
// path (#285). Reasons stored before this change are not rewritten.
func checkFailureText(err error) string {
	var apiErr *llm.APIError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, llm.ErrBadResponse):
		return "model returned an unusable response"
	case errors.Is(err, llm.ErrUnavailable), errors.As(err, &apiErr):
		return "model provider unavailable"
	}
	return "the check could not be completed"
}
