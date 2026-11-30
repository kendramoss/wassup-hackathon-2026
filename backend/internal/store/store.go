// Package store persists cases and their results. Cases is the seam: an
// in-memory implementation now, Firestore once the team's GCP project is
// available (same interface, no handler changes).
package store

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/clarify"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/router"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/tariffwatch"
)

// ErrNotFound means no case has that ID.
var ErrNotFound error = classedError{"store: case not found", "store_not_found"}

// classedError names its own log class (a closed value read by the log
// sanitiser, #285); it carries no case text.
type classedError struct{ msg, class string }

func (e classedError) Error() string    { return e.msg }
func (e classedError) LogClass() string { return e.class }

// Case is a stored case with everything computed for it.
type Case struct {
	PrivacyBasis         string          `json:"-"`
	PrivacySourceVersion uint64          `json:"privacy_source_version,omitempty"`
	ID                   string          `json:"id"`
	Date                 string          `json:"date"`
	Facts                string          `json:"facts"`
	Family               string          `json:"family,omitempty"`
	Product              *domain.Product `json:"product,omitempty"`
	Exclude              []string        `json:"exclude_rulings,omitempty"`
	// Jurisdiction is the market the question is asked for (D680); nil for
	// a case made before it, read as the United States.
	Jurisdiction  *domain.Jurisdiction `json:"jurisdiction,omitempty"`
	Japan         *domain.JapanInput   `json:"japan,omitempty"`
	CurrentOrigin *planner.KnownOrigin `json:"current_origin,omitempty"`
	Prediction    domain.Prediction    `json:"prediction"`
	Triage        domain.Triage        `json:"triage"`
	Router        *router.Label        `json:"router,omitempty"`
	Plan          *planner.Result      `json:"plan,omitempty"`
	Clarify       *clarify.Result      `json:"clarify,omitempty"`
	// Answers are the requester's answers to clarify questions, in order.
	Answers []Answer `json:"answers,omitempty"`
	// OriginalFacts is the facts before answers were appended.
	OriginalFacts string `json:"original_facts,omitempty"`
	// SourceFactsStatus says what happened to the uploaded document's own
	// facts for this prediction: included, omitted_product_edited or
	// omitted_too_long. Empty when the case had no such source.
	SourceFactsStatus string    `json:"source_facts_status,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	// ExportedAt is set when a ruling-request draft was produced.
	ExportedAt *time.Time `json:"exported_at,omitempty"`
	// Scenarios are alternative production setups predicted side by side.
	Scenarios []Scenario `json:"scenarios,omitempty"`
	// Watch is the latest re-check of the prediction against newer rulings.
	Watch *Watch `json:"watch,omitempty"`
	// Economics are the latest user economics (from a plan search or a
	// scenarios call), reused to price scenarios.
	Economics *planner.Economics `json:"economics,omitempty"`
	// Targets is the latest comparison of target countries.
	Targets *TargetComparison `json:"targets,omitempty"`
	// Chat is the conversation with the case agent, oldest first.
	Chat []ChatTurn `json:"chat,omitempty"`
	// History is the case's audit trail, oldest first (capped at MaxHistory).
	History []Event `json:"history,omitempty"`
	// Pinned cases (the seeded demos) list first and can be deleted only
	// with the admin token.
	Pinned bool `json:"pinned,omitempty"`
	// DisplayName is the user's name for the case on Cases home; the
	// product name stays as entered.
	DisplayName string `json:"display_name,omitempty"`
	// Owner is a hash of the visitor ID that created the case (D58); empty
	// for cases made before ownership or without a visitor ID. Never returned.
	// A signed-in user's case holds a hash of their email instead, prefixed
	// "u_" (D68).
	Owner string `json:"owner,omitempty"`
	// Workspace is the team workspace of the signed-in user who created the
	// case (D68); its members see the case. Empty for anonymous cases.
	Workspace string `json:"workspace,omitempty"`
	// BrokerReviews are the case's broker review links, oldest first (D200).
	// Their token hashes and draft snapshots are never returned to the owner.
	BrokerReviews []BrokerReview `json:"broker_reviews,omitempty"`
	// Broker workflow (BROKER_WORKFLOW, see broker.go): the review queue
	// item, the discussion, sign-offs, per-case roles and the filing package.
	Queue         *QueueItem     `json:"queue,omitempty"`
	Comments      []Comment      `json:"comments,omitempty"`
	Approvals     []Approval     `json:"approvals,omitempty"`
	Collaborators []Collaborator `json:"collaborators,omitempty"`
	Filing        *Filing        `json:"filing,omitempty"`
	// SupplierRequests are the case's supplier declaration requests, oldest
	// first (SUPPLIER_DECLARATIONS, see supplier.go). Token hashes and
	// supplier emails are never returned to the supplier.
	SupplierRequests []SupplierRequest `json:"supplier_requests,omitempty"`
	// OriginFacts are the facts the requester supplied to a rules check of
	// the case, by market ("eu", "uk"), attributed "user-supplied" and
	// timestamped (#770, D801). They are check inputs only: Facts and
	// Product above are never changed by them.
	OriginFacts map[string]*domain.SuppliedOriginFacts `json:"origin_facts,omitempty"`
	// FamilyFacts are the requester's answers to the case's family
	// questions (#770, D810), attributed "user-supplied" and timestamped.
	// Like OriginFacts they never change Facts or Product.
	FamilyFacts *domain.SuppliedFamilyFacts `json:"family_facts,omitempty"`
	// PredictionBeforeAnswers is the stored prediction as it was before
	// supplied answers first re-ran a rules-only market's check (D815):
	// kept so the original answer is never lost. Set once.
	PredictionBeforeAnswers *domain.Prediction `json:"prediction_before_answers,omitempty"`
	// DutyBasis is the duty basis the case's latest plan search priced it
	// on, and TariffWatch the latest re-check of it against a newer HTS
	// revision's data (#917, TARIFF_WATCH). Neither is part of the case
	// response; the tariff-watch route and command read them.
	DutyBasis   *tariffwatch.Basis  `json:"duty_basis,omitempty"`
	TariffWatch *tariffwatch.Result `json:"tariff_watch,omitempty"`
	// DataRegion is the data region of the deployment that created the
	// case (DATA_REGION, #873); empty when residency is off. A deployment
	// with a region never reads or writes a case tagged with another one.
	DataRegion string `json:"data_region,omitempty"`
}

// cloneSupplied detaches the supplied answers, so a read-time flag or a
// handler's change cannot write through a stored value.
func (c *Case) cloneSupplied() {
	c.OriginFacts = domain.CloneOriginFacts(c.OriginFacts)
	c.FamilyFacts = c.FamilyFacts.Clone()
	if c.PredictionBeforeAnswers != nil {
		p := c.PredictionBeforeAnswers.Clone()
		c.PredictionBeforeAnswers = &p
	}
}

// MaxHistory caps a case's audit trail; the oldest events are dropped.
const MaxHistory = 200

// Event is one entry in a case's audit trail: what happened, its outcome in
// one line, and the model and prompt versions behind it.
type Event struct {
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"` // predicted | answered | plan_searched | scenarios | targets_compared | watched | asked | exported | economics | pinned | unpinned | renamed | bom_updated | review_link_created | review_link_revoked | review_link_closed_on_pin | broker_decision
	Summary  string    `json:"summary"`
	Provider string    `json:"llm_provider,omitempty"`
	Model    string    `json:"model_id,omitempty"`
	Prompt   string    `json:"prompt_version,omitempty"`
	// Model usage behind the step: tokens summed over every call, the
	// estimated cost at the eval's promo prices, and the step's wall time.
	InputTokens  int     `json:"input_tokens,omitempty"`
	OutputTokens int     `json:"output_tokens,omitempty"`
	CostUSD      float64 `json:"cost_usd,omitempty"`
	LatencyMS    int64   `json:"latency_ms,omitempty"`
	// Actor is the email of the signed-in user who took the step (D68);
	// empty for anonymous visitors and with teams off.
	Actor string `json:"actor,omitempty"`
}

// Record appends an event to the audit trail.
func (c *Case) Record(e Event) {
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	c.History = append(c.History, e)
	if len(c.History) > MaxHistory {
		c.History = c.History[len(c.History)-MaxHistory:]
	}
}

// ChatTurn is one question to the case agent and its answer. What-ifs and
// steps are kept with the turn so a reload can show them (#112, #115).
type ChatTurn struct {
	Question string       `json:"question"`
	Answer   string       `json:"answer"`
	Cited    []string     `json:"cited_rulings"`
	At       time.Time    `json:"at"`
	WhatIfs  []ChatWhatIf `json:"what_ifs,omitempty"`
	Steps    []ChatStep   `json:"steps,omitempty"`
}

// ChatWhatIf is one what-if the agent ran while answering. Facts are the
// revised facts the engine re-ran (#115).
type ChatWhatIf struct {
	Change     string  `json:"change"`
	Origin     string  `json:"origin"`
	Confidence float64 `json:"confidence"`
	// CalibratedConfidence is the calibrated probability when the run had
	// one (D160).
	CalibratedConfidence *float64 `json:"calibrated_confidence,omitempty"`
	Decisive             string   `json:"decisive_step"`
	Facts                string   `json:"facts,omitempty"`
	// Regime is the regime that answered; Specialist, Scope, Route and
	// Reason are the dispatch and triage of that run (#319). Provisional is
	// set when the result was not regime-confirmed. All are omitted when
	// empty; a record without Regime predates them and is written out as
	// unknown and not confirmed (see MarshalJSON).
	Regime      string `json:"regime,omitempty"`
	Specialist  string `json:"specialist,omitempty"`
	Scope       string `json:"scope,omitempty"`
	Route       string `json:"route,omitempty"`
	Reason      string `json:"triage_reason,omitempty"`
	Provisional string `json:"provisional,omitempty"`
}

// LegacyProvisional is the provisional note given to a what-if saved before
// regime provenance was recorded.
const LegacyProvisional = "the regime of this saved what-if was not recorded, so it is not confirmed"

// MarshalJSON writes a what-if with no recorded regime as regime "unknown"
// with a provisional note, so omitted fields are never read as confirmed.
func (w ChatWhatIf) MarshalJSON() ([]byte, error) {
	type plain ChatWhatIf
	if w.Regime == "" {
		w.Regime = "unknown"
		if w.Provisional == "" {
			w.Provisional = LegacyProvisional
		}
	}
	return json.Marshal(plain(w))
}

// ChatStep is one tool call the agent made while answering.
type ChatStep struct {
	Tool string `json:"tool"`
	Arg  string `json:"arg,omitempty"`
}

// TargetComparison is a plan search per target country, ranked.
type TargetComparison struct {
	CheckedAt time.Time                 `json:"checked_at"`
	Ranked    []TargetSummary           `json:"ranked"`
	Results   map[string]planner.Result `json:"results"` // full plan search per target
}

// TargetSummary is one target country's outcome.
type TargetSummary struct {
	Rank          int          `json:"rank"`
	Target        string       `json:"target"`
	Status        string       `json:"status"` // plan | below_bar | no_plan | no_plant
	Best          *domain.Plan `json:"best"`   // best shown plan, or the closest below-bar plan
	ShownCount    int          `json:"shown_count"`
	MovesSearched int          `json:"moves_searched"`
}

// Scenario is one alternative production setup and its prediction.
type Scenario struct {
	Label      string            `json:"label"`
	Facts      string            `json:"facts"`
	Product    *domain.Product   `json:"product,omitempty"`
	Prediction domain.Prediction `json:"prediction"`
	Triage     domain.Triage     `json:"triage"`
	// Comparison is the yearly duty and cost against the current setup;
	// nil without economics. It is derived: it is worked out against the
	// case's baseline, which Basis names (httpapi.scenarioBasis).
	Comparison *planner.Comparison `json:"comparison,omitempty"`
	// Basis stamps what Comparison was worked out against. A reader that
	// finds a different basis recomputes the comparison; the definition
	// (Label, Facts, Product, Prediction) is the user's and always stays.
	Basis string `json:"basis,omitempty"`
}

// Watch statuses.
const (
	WatchUnchanged = "unchanged" // same origin with today's precedents
	WatchChanged   = "changed"   // a different origin with today's precedents
)

// Watch is a re-run of the engine with every precedent available today, so
// rulings CBP issued after the case date can count.
type Watch struct {
	CheckedAt  time.Time         `json:"checked_at"`
	Status     string            `json:"status"`
	Prediction domain.Prediction `json:"prediction"`
	// Newer are the precedents used that are dated after the case date.
	Newer []string `json:"newer_rulings"`
	// Provenance (#294), all omitted from results saved before it. Status
	// stays the origin comparison; Basis says why it can be trusted as a
	// precedent change. Regime is the regime whose engine produced
	// Prediction; OriginalRegime is the regime of the case's own prediction
	// ("" when its trace names no known engine). Scope and Specialist are the
	// dispatch states; Triage is the verdict for the watch result.
	Basis          string         `json:"basis,omitempty"`
	Regime         string         `json:"regime,omitempty"`
	OriginalRegime string         `json:"original_regime,omitempty"`
	Scope          string         `json:"scope,omitempty"`
	Specialist     string         `json:"specialist,omitempty"`
	Triage         *domain.Triage `json:"triage,omitempty"`
}

// Watch bases: why a watch result differs, or does not, from the case.
const (
	WatchBasisPrecedent             = "precedent"              // same regime and method: any change is the precedents
	WatchBasisRegime                = "regime"                 // a different regime's engine answered
	WatchBasisMethod                = "method"                 // same regime, a different engine method (prompt version)
	WatchBasisSpecialistUnavailable = "specialist_unavailable" // the stored regime's engine failed; provisional general
	WatchBasisUnverified            = "unverified"             // no stored label or unknown original regime: not comparable
)

// Step is how far the case has progressed in the UI flow.
func (c Case) Step() string {
	switch {
	case c.ExportedAt != nil:
		return "export"
	case c.Plan != nil:
		return "plan"
	case c.Prediction.Origin != "" || c.Prediction.Japan != nil:
		return "origin"
	}
	return "product"
}

// Answer is one requester answer to a clarify question.
type Answer struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// RecentLister is a store that can list pinned cases plus the n newest
// others without reading every case (Firestore, D58).
type RecentLister interface {
	ListRecent(ctx context.Context, n int) ([]Case, error)
}

// ListRecent lists every pinned case plus the n most recently updated
// others, pinned first, using the store's own query when it has one.
func ListRecent(ctx context.Context, cs Cases, n int) ([]Case, error) {
	if rl, ok := cs.(RecentLister); ok {
		return rl.ListRecent(ctx, n)
	}
	all, err := cs.List(ctx)
	if err != nil {
		return nil, err
	}
	return CapRecent(all, n), nil
}

// WorkspaceLister is a store that can list one workspace's cases without
// reading every case (Firestore, D68).
type WorkspaceLister interface {
	ListWorkspace(ctx context.Context, workspace string) ([]Case, error)
}

// ListWorkspace lists the cases of a team workspace, newest first, using
// the store's own query when it has one.
func ListWorkspace(ctx context.Context, cs Cases, workspace string) ([]Case, error) {
	if workspace == "" {
		return nil, nil
	}
	if wl, ok := cs.(WorkspaceLister); ok {
		return wl.ListWorkspace(ctx, workspace)
	}
	all, err := cs.List(ctx)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, c := range all {
		if c.Workspace == workspace {
			out = append(out, c)
		}
	}
	return out, nil
}

// OwnerLister is a store that can list one owner's cases without reading
// every case. Optional, like RecentLister and WorkspaceLister (#301).
type OwnerLister interface {
	ListOwner(ctx context.Context, owner string, n int) ([]Case, error)
}

// ListOwner lists the cases whose Owner is owner: the owner's pinned cases
// plus the n most recently updated others, pinned first then newest. The
// owner is applied BEFORE the cap, so another owner's newer cases can never
// push this owner's out. An empty owner lists nothing (cases with no owner
// are not "owned by the empty owner"). A store without a ListOwner falls
// back to one full List, filtered here: correct, but it reads every case.
func ListOwner(ctx context.Context, cs Cases, owner string, n int) ([]Case, error) {
	if owner == "" {
		return nil, nil
	}
	if ol, ok := cs.(OwnerLister); ok {
		return ol.ListOwner(ctx, owner, n)
	}
	all, err := cs.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []Case
	for _, c := range all {
		if c.Owner == owner {
			c.cloneSupplied()
			out = append(out, c)
		}
	}
	return CapRecent(out, n), nil
}

// CapRecent sorts cases pinned first then newest, and keeps every pinned
// case plus the first n others.
func CapRecent(cs []Case, n int) []Case {
	sortNewest(cs)
	out := cs[:0]
	others := 0
	for _, c := range cs {
		if !c.Pinned {
			if others >= n {
				continue
			}
			others++
		}
		out = append(out, c)
	}
	return out
}

// Cases stores cases.
type Cases interface {
	Put(ctx context.Context, c Case) error
	Get(ctx context.Context, id string) (Case, error)
	// Update re-reads the case, applies fn, and writes that case back.
	// A handler that did slow work must use this instead of writing the
	// case it read earlier: that copy is stale, and Put would wipe
	// anything saved in the meantime (#111). fn may run more than once
	// and must only change the case it is given. ErrNotFound if there is
	// no such case. If fn returns an error, nothing is written.
	Update(ctx context.Context, id string, fn func(*Case) error) (Case, error)
	// List returns all cases: pinned first, then most recently updated.
	List(ctx context.Context) ([]Case, error)
	// Delete removes a case; ErrNotFound if there is none.
	Delete(ctx context.Context, id string) error
}

// Memory is an in-process Cases store. Data is lost on restart and not shared
// between Cloud Run instances; Firestore replaces it in deployment.
type Memory struct {
	privacyDelete func(context.Context, string) error
	mu            sync.RWMutex
	cases         map[string]Case
}

// NewMemory returns an empty store.
func NewMemory() *Memory { return &Memory{cases: map[string]Case{}} }

// Put implements Cases.
func (m *Memory) Put(ctx context.Context, c Case) error {
	if err := checkPrivacyWrite(ctx, c.ID); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.cases[c.ID]; ok {
		if err := comparePrivacyWrite(ctx, c.ID, old.PrivacySourceVersion); err != nil {
			return err
		}
		c.PrivacySourceVersion = nextPrivacyVersion(old, c)
	} else {
		if err := comparePrivacyWrite(ctx, c.ID, 0); err != nil {
			return err
		}
		c.PrivacySourceVersion = 1
	}
	m.cases[c.ID] = c
	return nil
}

// List implements Cases.
func (m *Memory) List(_ context.Context) ([]Case, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Case, 0, len(m.cases))
	for _, c := range m.cases {
		c.cloneSupplied()
		out = append(out, c)
	}
	sortNewest(out)
	return out, nil
}

// ListOwner implements OwnerLister.
func (m *Memory) ListOwner(_ context.Context, owner string, n int) ([]Case, error) {
	if owner == "" {
		return nil, nil
	}
	m.mu.RLock()
	var out []Case
	for _, c := range m.cases {
		if c.Owner == owner {
			c.cloneSupplied()
			out = append(out, c)
		}
	}
	m.mu.RUnlock()
	return CapRecent(out, n), nil
}

func sortNewest(cs []Case) {
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].Pinned != cs[j].Pinned {
			return cs[i].Pinned
		}
		if !cs[i].UpdatedAt.Equal(cs[j].UpdatedAt) {
			return cs[i].UpdatedAt.After(cs[j].UpdatedAt)
		}
		return cs[i].ID > cs[j].ID
	})
}

// Get implements Cases.
func (m *Memory) Get(_ context.Context, id string) (Case, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.cases[id]
	if !ok {
		return Case{}, ErrNotFound
	}
	c.cloneSupplied()
	return c, nil
}

// Update implements Cases. The lock is held across the read, fn, and write.
func (m *Memory) Update(ctx context.Context, id string, fn func(*Case) error) (Case, error) {
	if err := checkPrivacyWrite(ctx, id); err != nil {
		return Case{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.cases[id]
	if !ok {
		return Case{}, ErrNotFound
	}
	if err := comparePrivacyWrite(ctx, id, c.PrivacySourceVersion); err != nil {
		return Case{}, err
	}
	// Detach the slices a handler appends to, so a failing fn cannot
	// write through the stored case.
	c.Chat = append([]ChatTurn(nil), c.Chat...)
	c.History = append([]Event(nil), c.History...)
	c.Scenarios = append([]Scenario(nil), c.Scenarios...)
	c.Answers = append([]Answer(nil), c.Answers...)
	c.Exclude = append([]string(nil), c.Exclude...)
	c.cloneSupplied()
	old := c
	oldDigest := PrivacySourceDigest(c)
	if err := fn(&c); err != nil {
		return Case{}, err
	}
	c.PrivacySourceVersion = old.PrivacySourceVersion
	if c.PrivacySourceVersion == 0 {
		c.PrivacySourceVersion = 1
	}
	if oldDigest != PrivacySourceDigest(c) {
		c.PrivacySourceVersion++
	}
	m.cases[id] = c
	c.cloneSupplied()
	return c, nil
}

// Delete implements Cases.
func (m *Memory) Delete(ctx context.Context, id string) error {
	if m.privacyDelete != nil {
		if err := m.privacyDelete(ctx, id); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.cases[id]; !ok {
		return ErrNotFound
	}
	delete(m.cases, id)
	return nil
}

var _ Cases = (*Memory)(nil)
