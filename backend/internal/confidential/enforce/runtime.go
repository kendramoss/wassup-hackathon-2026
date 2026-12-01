package enforce

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/envelope"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
)

// DefaultPolicy is the one trusted policy of this release: the processor the
// server is configured with. Change the recipient or any rule by publishing a
// higher version; every lease, cache and signature bound to the old version
// then stops being valid.
func DefaultPolicy() confidential.Policy {
	p, err := confidential.NewPolicy("product-default", 1, "configured_processor", 30*time.Minute)
	if err != nil {
		panic(err) // constants, covered by a test
	}
	return p
}

// Pinger proves the privacy store accepts transactional writes.
type Pinger interface {
	Ping(ctx context.Context, probeID string) error
}

// PendingAuthorizer is installed while no real case-ownership authorizer is
// wired: it denies every request, so every customer send is refused with a
// typed error and readiness reports the missing wiring. It is the explicit
// fail-closed state, never a permissive default.
type PendingAuthorizer struct{}

// Authorize implements confidential.Authorizer.
func (PendingAuthorizer) Authorize(context.Context, confidential.Principal, confidential.Scope, confidential.Purpose) error {
	return confidential.ErrDenied
}

// Config wires a Runtime. Every field except Policy is required.
type Config struct {
	Keys       confidential.Keyring
	Store      confidential.Store
	Pinger     Pinger
	Authorizer confidential.Authorizer
	Detector   *confidential.Detector
	Now        func() time.Time
	Policy     confidential.Policy // zero: DefaultPolicy()
}

// Runtime is the composed privacy runtime of one server process.
type Runtime struct {
	svc        *confidential.Service
	authorizer confidential.Authorizer
	pols       *confidential.Policies
	det        *confidential.Detector
	clock      func() time.Time
	policy     confidential.Policy
	pinger     Pinger
	pending    bool
	constOnly  bool

	cacheMAC []byte
	sealer   *envelope.Sealer
	prov     *provenance

	mu       sync.Mutex
	probes   map[[32]byte]bool
	guarded  map[string]bool
	required map[string]bool
}

// New builds the runtime. A missing key, store, authorizer, detector or clock
// is an error, never a degraded mode.
func New(cfg Config) (*Runtime, error) {
	if cfg.Pinger == nil {
		return nil, errors.New("privacy: a store probe is required")
	}
	if cfg.Policy.ID == "" {
		cfg.Policy = DefaultPolicy()
	}
	pols, err := confidential.NewPolicies(cfg.Policy)
	if err != nil {
		return nil, err
	}
	svc, err := confidential.NewService(confidential.Config{Keys: cfg.Keys, Store: cfg.Store, Authorizer: cfg.Authorizer,
		Policies: pols, Detector: cfg.Detector, Now: cfg.Now})
	if err != nil {
		return nil, err
	}
	master := cfg.Keys.Keys[cfg.Keys.Current]
	sealer, err := envelope.NewSealer(master, "confidential.cache.v1")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", confidential.ErrInvalidKey, err)
	}
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte("confidential.cache.key.v1"))
	_, pending := cfg.Authorizer.(PendingAuthorizer)
	return &Runtime{svc: svc, authorizer: cfg.Authorizer, pols: pols, det: cfg.Detector, clock: cfg.Now, policy: cfg.Policy, pinger: cfg.Pinger, pending: pending,
		cacheMAC: mac.Sum(nil), sealer: sealer, prov: newProvenance(cfg.Policy.Recipient, cfg.Now),
		probes: map[[32]byte]bool{}, guarded: map[string]bool{}, required: map[string]bool{}}, nil
}

// NewConstantOnly builds a runtime that can send ONLY registered constant
// probes (the -smoke command). It has no store, key or case access, so no
// customer, MCP or public-query send and no cache can work.
func NewConstantOnly(now func() time.Time) *Runtime {
	return &Runtime{clock: now, constOnly: true, prov: newProvenance("configured_processor", now),
		probes: map[[32]byte]bool{}, guarded: map[string]bool{}, required: map[string]bool{}}
}

// SourceDigest is a keyed, value-free identity for internal source metadata.
// It is not an authorization credential and is never an unkeyed content hash.
func (rt *Runtime) SourceDigest(parts ...string) string {
	m := hmac.New(sha256.New, rt.cacheMAC)
	m.Write([]byte("source.v1"))
	for _, p := range parts {
		m.Write([]byte{0})
		m.Write([]byte(p))
	}
	return "sd_" + hex.EncodeToString(m.Sum(nil))
}

// Policy is the trusted policy scopes must name.
func (rt *Runtime) Policy() confidential.Policy { return rt.policy }

// PolicyRef is what a Scope's Policy field must be.
func (rt *Runtime) PolicyRef() confidential.PolicyRef {
	return confidential.PolicyRef{ID: rt.policy.ID, Version: rt.policy.Version}
}

// Service is the compile/restore service. Only trusted workflow code gets it;
// model guards and callers receive Views, never the restore methods.
func (rt *Runtime) Service() *confidential.Service { return rt.svc }

// CallerAuthorizer exposes only the trusted wiring seam, never a reverse map.
func (rt *Runtime) CallerAuthorizer() confidential.Authorizer { return rt.authorizer }

func (rt *Runtime) now() time.Time { return rt.clock() }

// BindCompiled binds the operation of a fresh Compile to ctx. It does not trust
// the Compiled value: it opens the STORED lease (which must exist, be
// unexpired, belong to this principal and be authorized and current) and
// requires the stored lease's purpose and scope to match the arguments. The
// stored lease, not the caller's copy, supplies the operation's lifetime and
// context identity. Pass the returned ctx to every engine, verifier, planner,
// agent and cache call of the request, and End the operation when it finishes.
func (rt *Runtime) BindCompiled(ctx context.Context, p confidential.Principal, purpose confidential.Purpose, c confidential.Compiled) (context.Context, *Operation, error) {
	if rt.svc == nil {
		return ctx, nil, errNoOperation
	}
	if purpose != confidential.PurposeCustomerWorkflow && purpose != confidential.PurposeMCPModel {
		return ctx, nil, errPurpose
	}
	if p.Tenant == "" || p.Subject == "" || c.Context.Scope.Tenant != p.Tenant {
		return ctx, nil, blocked("unknown_caller_classification", "the principal does not own the context", confidential.ErrDenied)
	}
	l, _, err := rt.svc.OpenLeaseAt(ctx, p, c.Lease.ID, 0)
	if err != nil {
		return ctx, nil, fromCore(err)
	}
	if l.Purpose != purpose || l.Subject != p.Subject || l.Scope != c.Context.Scope {
		return ctx, nil, blocked("unknown_caller_classification", "the lease was not granted for this operation", confidential.ErrDenied)
	}
	bound, op := rt.bind(ctx, p, purpose, confidential.ContextRef{Scope: l.Scope, Entries: l.Entries}, l)
	return bound, op, nil
}

func (rt *Runtime) bind(ctx context.Context, p confidential.Principal, purpose confidential.Purpose, ref confidential.ContextRef, l confidential.Lease) (context.Context, *Operation) {
	op := &Operation{rt: rt, releaseContext: context.WithoutCancel(ctx), principal: p, purpose: purpose, ref: ref, leaseID: l.ID, expires: l.Expires, checkedAt: rt.now(), frozen: map[[32]byte]frozenRequest{}}
	bound := context.WithValue(ctx, opKey{}, opCtx{op})
	bound = retrieval.WithQueryProjection(bound, func(queryContext context.Context, query string) (string, error) {
		current, ok := OperationFrom(queryContext)
		if !ok || current != op {
			return "", errNoOperation
		}
		view, err := op.validate(queryContext, true)
		if err != nil {
			return "", err
		}
		projected, err := confidential.SemanticQuery(view, query)
		if err != nil {
			return "", fromCore(err)
		}
		return projected, nil
	})
	return bound, op
}

// BindContext re-opens an earlier context (a later chat turn, an agent run, a
// stream) under a NEW bounded lease: it re-validates authorization, policy,
// source version and deletion, then takes a lease whose lifetime is the
// policy's LeaseTTL. Ending the operation releases that lease; the context
// itself is retained independently.
func (rt *Runtime) BindContext(ctx context.Context, p confidential.Principal, ref confidential.ContextRef, purpose confidential.Purpose) (context.Context, *Operation, error) {
	if rt.svc == nil {
		return ctx, nil, errNoOperation
	}
	if purpose != confidential.PurposeCustomerWorkflow && purpose != confidential.PurposeMCPModel {
		return ctx, nil, errPurpose
	}
	l, err := rt.svc.LeaseContext(ctx, p, ref, purpose)
	if err != nil {
		return ctx, nil, fromCore(err)
	}
	ctx, op := rt.bind(ctx, p, purpose, ref, l)
	return ctx, op, nil
}

// BindPublic marks ctx as a public external query: the request must carry no
// detectable private data and no token, or it is refused. Use it only for
// queries built from a public-field allowlist, never for text derived from a
// customer's input.
func (rt *Runtime) BindPublic(ctx context.Context) context.Context {
	op := &Operation{rt: rt, purpose: confidential.PurposePublicQuery}
	return context.WithValue(ctx, opKey{}, opCtx{op})
}

func (rt *Runtime) cacheKey(s confidential.Scope, label string, a Audience, parts ...string) string {
	m := hmac.New(sha256.New, rt.cacheMAC)
	m.Write([]byte(label + "\x00" + scopeNamespace(s) + "\x00" + string(a)))
	for _, p := range parts {
		m.Write([]byte{0})
		m.Write([]byte(p))
	}
	return "ck1_" + hex.EncodeToString(m.Sum(nil))
}

// RegisterWorkflowBindings is called only by the authenticated HTTP composition
// after installing the matching authority and workflow preparation hooks.
func (rt *Runtime) RegisterWorkflowBindings() { rt.mark("workflow:bindings") }

// Require declares model/cache roles that must be guarded before the runtime
// reports ready; GuardModel, GuardEmbedder and ScopedBlobs mark them.
func (rt *Runtime) Require(roles ...string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for _, r := range roles {
		rt.required[r] = true
	}
}

func (rt *Runtime) mark(role string) {
	rt.mu.Lock()
	rt.guarded[role] = true
	rt.mu.Unlock()
}

// ReadinessError is a readiness failure with a fixed public message.
type ReadinessError struct{ Reason string }

func (e *ReadinessError) Error() string { return "privacy not ready: " + e.Reason }
func (e *ReadinessError) PublicMessage() string {
	return "privacy protection is not ready: " + e.Reason
}

// Check is the readiness probe: store transactions work, the trusted policy is
// current, the caller authorizer is wired, and every required guard and cache
// scope is installed. A revision that fails it must not take traffic.
func (rt *Runtime) Check(ctx context.Context) error {
	if rt.constOnly || rt.svc == nil {
		return &ReadinessError{"constant-probe-only runtime"}
	}
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return &ReadinessError{"no randomness for the store probe"}
	}
	if err := rt.pinger.Ping(ctx, "probe_"+hex.EncodeToString(rnd[:])); err != nil {
		return &ReadinessError{"the privacy store is not writable"}
	}
	if p, ok := rt.pols.Current(rt.policy.ID); !ok || p.Version != rt.policy.Version {
		return &ReadinessError{"the privacy policy is not registered"}
	}
	if rt.pending {
		return &ReadinessError{"case authorization for model sends is not wired"}
	}
	rt.mu.Lock()
	var missing []string
	for r := range rt.required {
		if !rt.guarded[r] {
			missing = append(missing, r)
		}
	}
	rt.mu.Unlock()
	if len(missing) > 0 {
		sort.Strings(missing)
		return &ReadinessError{"unguarded: " + strings.Join(missing, ", ")}
	}
	return nil
}

// Guarded lists the roles guarded so far, for tests and diagnostics.
func (rt *Runtime) Guarded() []string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	var out []string
	for r := range rt.guarded {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// ProbeModel registers constant-data probe requests and returns a Model that
// marks exactly those requests as trusted constants for the guard beneath it.
// Hand it only to health checks and the smoke command. A request that is not
// byte-identical to a registered probe passes through unmarked and is refused
// like any other uncontexted call; there is no way to make a request
// "constant" at call time.
func (rt *Runtime) ProbeModel(m llm.Model, probes ...llm.Request) llm.Model {
	own := map[[32]byte]bool{}
	rt.mu.Lock()
	for _, p := range probes {
		d, err := digest(p)
		if err != nil {
			panic("enforce: a constant probe must be encodable") // programming error at composition
		}
		own[d] = true
		rt.probes[d] = true
	}
	rt.mu.Unlock()
	return probeModel{next: m, own: own}
}

type probeModel struct {
	next llm.Model
	own  map[[32]byte]bool
}

func (p probeModel) Provider() string { return p.next.Provider() }

func (p probeModel) Generate(ctx context.Context, req llm.Request) (llm.Response, error) {
	if d, err := digest(req); err == nil && p.own[d] {
		ctx = context.WithValue(ctx, probeKey{}, true)
	}
	return p.next.Generate(ctx, req)
}

func (rt *Runtime) isProbe(ctx context.Context, req llm.Request) bool {
	if v, _ := ctx.Value(probeKey{}).(bool); !v {
		return false
	}
	d, err := digest(req)
	if err != nil {
		return false
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.probes[d]
}
