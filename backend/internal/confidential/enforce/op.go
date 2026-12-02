package enforce

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// Audience is who a cached or replayed output is for. A payload built for a
// person (restored names, saved-case JSON) must never be replayed to a model
// client, so audience is part of every cache key.
type Audience string

const (
	AudienceModel Audience = "model"
	AudienceHuman Audience = "human"
)

type opKey struct{}
type probeKey struct{}

// recheckEvery bounds how often a cache hit re-validates its context. A raw
// provider send always re-validates in full.
const recheckEvery = 2 * time.Second

// frozenMax bounds the prepared requests one operation remembers.
const frozenMax = 64

// Operation is the trusted envelope of one customer or MCP-model workflow:
// who is acting (from the verified principal, never a header), why, and which
// case-version context the work belongs to. Server code creates it with
// Runtime.BindCompiled or Runtime.BindContext AFTER authentication and
// Compile, and binds it to the ctx every engine, verifier, planner, agent and
// cache call receives. It carries no values.
//
// One Operation is shared by every goroutine of the operation (votes, plan
// variants, retries, fallback), so they share one vocabulary and one frozen
// preparation of each request.
type Operation struct {
	rt             *Runtime
	principal      confidential.Principal
	purpose        confidential.Purpose
	releaseContext context.Context
	leaseID        string    // the actual stored lease that bounds the operation
	expires        time.Time // that lease's expiry, checked locally on every use

	mu        sync.Mutex
	ref       confidential.ContextRef
	checkedAt time.Time
	closed    bool
	frozen    map[[32]byte]frozenRequest
	order     [][32]byte
	// groups are the registered process ids the guard may keep in a tainted
	// table region.
	groups []string
}

type frozenRequest struct {
	req  llm.Request
	view confidential.View
}

// SetTextGroups records the registered process ids the guard may keep in a
// tainted table region.
func (o *Operation) SetTextGroups(groups []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.groups = append([]string(nil), groups...)
}

// InheritTextGroups copies them from another operation (a child operation for
// background work on the same request).
func (o *Operation) InheritTextGroups(from *Operation) {
	if from == nil {
		return
	}
	from.mu.Lock()
	groups := append([]string(nil), from.groups...)
	from.mu.Unlock()
	o.SetTextGroups(groups)
}

// Principal is the authenticated caller.
func (o *Operation) Principal() confidential.Principal { return o.principal }

// Purpose is why the operation sends.
func (o *Operation) Purpose() confidential.Purpose { return o.purpose }

// Scope is the case-version context the operation works in.
func (o *Operation) Scope() confidential.Scope {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.ref.Scope
}

// Ref is the current value-free context identity (it grows as the vocabulary
// does).
func (o *Operation) Ref() confidential.ContextRef {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.ref
}

// End closes the operation: every later send, cache hit and store under it is
// refused, and its lease is released (best effort, bounded). The saved
// vocabulary is untouched: ending an operation never destroys the map a saved
// case needs. Call it when the request finishes (defer).
func (o *Operation) End() {
	o.mu.Lock()
	was := o.closed
	o.closed = true
	o.frozen = nil
	id := o.leaseID
	o.mu.Unlock()
	if was || id == "" || o.rt == nil || o.rt.svc == nil {
		return
	}
	base := o.releaseContext
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(base, 5*time.Second)
	defer cancel()
	_ = o.rt.svc.ReleaseLease(ctx, o.principal, id)
}

// Prepared extends the operation to the context a Service.Prepare of its own
// scope returned, so later reads under it (precedent search) know the values
// that call tokenized.
func (o *Operation) Prepared(p confidential.Prepared) { o.setRef(p.Context) }

func (o *Operation) setRef(r confidential.ContextRef) {
	o.mu.Lock()
	if r.Scope == o.ref.Scope && r.Entries > o.ref.Entries {
		o.ref = r
	}
	o.mu.Unlock()
}

// validate re-checks the operation. The local lifetime checks (ended, lease
// expiry) run on EVERY call. The authoritative check (the stored lease still
// exists, unexpired and granted to this subject; authorization, policy and
// source version are current; the case exists) runs when force is set, and
// otherwise at most every recheckEvery: only cache READS may pass false. Sends
// and every operation that creates, writes or replays state force.
func (o *Operation) validate(ctx context.Context, force bool) (confidential.View, error) {
	o.mu.Lock()
	ref, closed, exp, last := o.ref, o.closed, o.expires, o.checkedAt
	o.mu.Unlock()
	now := o.rt.now()
	if closed {
		return confidential.View{}, blocked("stale_or_deleted_context", "the operation has ended", nil)
	}
	if !exp.IsZero() && !now.Before(exp) {
		return confidential.View{}, blocked("stale_or_deleted_context", "the operation lease expired", confidential.ErrLeaseExpired)
	}
	if !force && !last.IsZero() && now.Sub(last) < recheckEvery && now.After(last) {
		return confidential.View{}, nil
	}
	var v confidential.View
	var err error
	if o.leaseID != "" {
		_, v, err = o.rt.svc.OpenLeaseAt(ctx, o.principal, o.leaseID, ref.Entries)
	} else {
		v, err = o.rt.svc.OpenContext(ctx, o.principal, ref, o.purpose)
	}
	if err != nil {
		return confidential.View{}, fromCore(err)
	}
	o.mu.Lock()
	o.checkedAt = now
	o.mu.Unlock()
	return v, nil
}

// CacheKey is the value-free, tenant/context/policy-namespaced key for a
// response, replay, idempotency or stream cache. parts are hashed with a key
// derived from the privacy key, so neither a content hash nor a client-chosen
// idempotency key appears in storage or logs. Audience is part of the key.
func (o *Operation) CacheKey(a Audience, parts ...string) string {
	return o.rt.cacheKey(o.Scope(), "key", a, parts...)
}

type opCtx struct{ op *Operation }

// OperationFrom returns the operation bound to ctx.
func OperationFrom(ctx context.Context) (*Operation, bool) {
	v, ok := ctx.Value(opKey{}).(opCtx)
	return v.op, ok && v.op != nil
}

func scopeNamespace(s confidential.Scope) string {
	return hashHex("ns1", s.Tenant, s.Case, s.Source, strconv.FormatUint(s.SourceVersion, 10), s.Policy.ID, strconv.FormatUint(uint64(s.Policy.Version), 10))
}

func hashHex(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(strconv.Itoa(len(p))))
		h.Write([]byte{':'})
		h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Audience is who the operation's outputs are for: the external model client
// for an MCP model operation, a person's application session for the product
// workflows (whose results are restored for display).
func (o *Operation) Audience() Audience {
	if o.purpose == confidential.PurposeMCPModel {
		return AudienceModel
	}
	return AudienceHuman
}

// FlightKey scopes a plan-flight or idempotency key to the operation in ctx:
// the result is an HMAC inside tenant, case, source version, policy version
// and audience, so a retry joins or replays only inside its own scope and a
// human-audience payload is never handed to a model client. ok is false for no
// operation, a public one, an ended or stale one: such a caller is not
// deduplicated and its result is not kept.
func (rt *Runtime) FlightKey(ctx context.Context, key string) (string, bool) {
	op, ok := OperationFrom(ctx)
	if !ok || op.rt != rt || op.purpose == confidential.PurposePublicQuery {
		return "", false
	}
	if _, err := op.validate(ctx, true); err != nil {
		return "", false
	}
	return rt.cacheKey(op.Scope(), "flight", op.Audience(), key), true
}
