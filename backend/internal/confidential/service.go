package confidential

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/envelope"
)

// sealPurpose labels the privacy key derivation. The caller must supply a
// DEDICATED privacy master key; do not reuse audit, session or webhook keys.
const sealPurpose = "confidential.context.v1"

// maxAttempts bounds the compare-and-set retry loop of one compile.
const maxAttempts = 16

// Keyring holds the privacy master keys by id. Current seals new records; any
// loaded key opens records sealed under it. Rotation: load old and new keys,
// set Current to the new one, call Reseal for each case, then drop the old key.
type Keyring struct {
	Current string
	Keys    map[string][]byte
}

// Config wires a Service. Every field is required; there is no permissive
// default for any of them.
type Config struct {
	Keys       Keyring
	Store      Store
	Authorizer Authorizer
	Policies   *Policies
	Detector   *Detector
	Now        func() time.Time
}

// Service compiles confidential cases into sealed case-version contexts and
// grants short operation leases on them. It is safe for concurrent use.
type Service struct {
	cfg     Config
	sealers map[string]*envelope.Sealer
}

// NewService validates the configuration. A missing store, authorizer, policy
// registry, detector, clock or key is an error, never a degraded mode.
func NewService(cfg Config) (*Service, error) {
	switch {
	case cfg.Store == nil:
		return nil, errors.New("confidential: a store is required")
	case cfg.Authorizer == nil:
		return nil, errors.New("confidential: an authorizer is required")
	case cfg.Policies == nil:
		return nil, errors.New("confidential: a policy registry is required")
	case cfg.Detector == nil:
		return nil, errors.New("confidential: a detector is required")
	case !cfg.Detector.HasNER():
		return nil, errors.New("confidential: the detector must include the local entity recognizer; a patterns-only service is not constructible")
	case cfg.Now == nil:
		return nil, errors.New("confidential: a clock is required")
	}
	if _, ok := cfg.Keys.Keys[cfg.Keys.Current]; !ok || cfg.Keys.Current == "" {
		return nil, fmt.Errorf("%w: the current privacy key is not loaded", ErrInvalidKey)
	}
	s := &Service{cfg: cfg, sealers: map[string]*envelope.Sealer{}}
	for id, k := range cfg.Keys.Keys {
		if !idPattern.MatchString(id) {
			return nil, fmt.Errorf("%w: bad key id", ErrInvalidKey)
		}
		sl, err := envelope.NewSealer(k, sealPurpose)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidKey, err)
		}
		s.sealers[id] = sl
	}
	return s, nil
}

// Compiled is the result of one Compile: a lease, the frozen map the build
// function saw, and a value-free report.
type Compiled struct {
	Lease   Lease
	Context ContextRef
	View    View
	Report  Report
}

// ContextRef is a value-free identity of the context state a projection was
// built against: the scope and how many vocabulary entries it used. It holds
// no tokens and no values, so it is safe to log, store beside a cache entry or
// pass to a worker.
type ContextRef struct {
	Scope   Scope
	Entries int
}

// CacheNamespace is a value-free string that separates cache entries by
// tenant, case, source, source version, policy id and version, and entry
// count. Tenant and case identifiers are not secrets. A cache must use it as a
// key prefix AND call Service.OpenContext before serving a hit: the namespace
// alone says nothing about deletion, a newer source version, a policy change
// or the caller's authorization.
func (r ContextRef) CacheNamespace() string {
	return ctxString(r.Scope, uint64(r.Entries), "cache")
}

// ErrAuthorizerUnavailable is returned when the Authorizer failed for a reason
// other than a denial. Request handling fails closed either way, but an
// outage is reported as privacy_service_unavailable, not as a denial.
var ErrAuthorizerUnavailable = errors.New("confidential: authorizer unavailable")

func (s *Service) authorize(ctx context.Context, p Principal, sc Scope, purpose Purpose) error {
	err := s.cfg.Authorizer.Authorize(ctx, p, sc, purpose)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrDenied):
		return ErrDenied
	default:
		return ErrAuthorizerUnavailable
	}
}

// check validates the scope, tenant binding, policy and authorization.
func (s *Service) check(ctx context.Context, p Principal, sc Scope, purpose Purpose) (Policy, error) {
	if err := sc.Validate(); err != nil {
		return Policy{}, err
	}
	if p.Tenant == "" || p.Subject == "" || p.Tenant != sc.Tenant {
		return Policy{}, ErrDenied
	}
	if err := s.authorize(ctx, p, sc, purpose); err != nil {
		return Policy{}, err
	}
	pol, ok := s.cfg.Policies.Current(sc.Policy.ID)
	if !ok {
		return Policy{}, ErrUntrustedPolicy
	}
	if pol.Version != sc.Policy.Version {
		return Policy{}, ErrStale
	}
	return pol, nil
}

func ctxString(sc Scope, rev uint64, keyID string) string {
	parts := []string{"ctx1", sc.Tenant, sc.Case, sc.Source, strconv.FormatUint(sc.SourceVersion, 10), sc.Policy.ID,
		strconv.FormatUint(uint64(sc.Policy.Version), 10), strconv.FormatUint(rev, 10), keyID}
	var b strings.Builder
	for _, x := range parts {
		b.WriteString(strconv.Itoa(len(x)))
		b.WriteByte(':')
		b.WriteString(x)
	}
	return b.String()
}

type sealedBody struct {
	Entries []entry `json:"e"`
}

func (s *Service) seal(sc Scope, rev uint64, entries []entry) (Record, error) {
	raw, err := json.Marshal(sealedBody{Entries: entries})
	if err != nil {
		return Record{}, err
	}
	id := s.cfg.Keys.Current
	sealed, err := s.sealers[id].Seal(string(raw), ctxString(sc, rev, id))
	if err != nil {
		return Record{}, err
	}
	return Record{Scope: sc, Revision: rev, KeyID: id, Sealed: sealed}, nil
}

func (s *Service) open(rec Record) ([]entry, error) {
	sl, ok := s.sealers[rec.KeyID]
	if !ok {
		return nil, ErrInvalidKey
	}
	plain, err := sl.Open(rec.Sealed, ctxString(rec.Scope, rec.Revision, rec.KeyID))
	if err != nil {
		return nil, ErrInvalidKey
	}
	var body sealedBody
	if err := json.Unmarshal([]byte(plain), &body); err != nil {
		return nil, ErrInvalidKey
	}
	return body.Entries, nil
}

// mapStore translates store sentinels into the service's public errors.
func mapStore(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrDeleted):
		return ErrStale
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrConflict), errors.Is(err, ErrInvalidKey):
		return err
	default:
		return fmt.Errorf("%w: %v", ErrStoreUnavailable, err)
	}
}

func opaqueID(prefix string) (string, error) {
	var b [17]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return prefix + strings.ToLower(tokenEnc.EncodeToString(b[:])[:26]), nil
}

// currentVersion returns the highest source version recorded for the scope's
// source, and ErrStale if the case is deleted.
func (s *Service) currentVersion(ctx context.Context, sc Scope) (uint64, error) {
	recs, err := s.cfg.Store.ListCase(ctx, sc.Tenant, sc.Case)
	if err != nil {
		return 0, mapStore(err)
	}
	var max uint64
	for _, r := range recs {
		if r.Scope.Source == sc.Source && r.Scope.SourceVersion > max {
			max = r.Scope.SourceVersion
		}
	}
	return max, nil
}

// Compile authorises the caller, then runs build against a projector over the
// case-version context for sc, creating the context if needed, and returns a
// lease on the frozen map build saw.
//
// build must be a pure function of its inputs: if another compile appends to
// the same context first, the compare-and-set fails and build runs again over
// the newer vocabulary, so the output only ever uses committed tokens. Tokens
// are stable per (tenant, case, source, source version, policy version) and
// append-only. Compile fails with ErrStale if sc.SourceVersion is older than a
// version already compiled, if the policy version is not current, or if the
// case was deleted. Only the customer-workflow and MCP model purposes compile.
func (s *Service) Compile(ctx context.Context, p Principal, sc Scope, purpose Purpose, build func(*Projector) error) (Compiled, error) {
	core, err := s.compile(ctx, p, sc, purpose, build)
	if err != nil {
		return Compiled{}, err
	}
	id, err := opaqueID("ls_")
	if err != nil {
		return Compiled{}, ErrStoreUnavailable
	}
	now := s.cfg.Now()
	lease := Lease{ID: id, Scope: sc, Purpose: purpose, Subject: p.Subject, Entries: core.Context.Entries, Issued: now, Expires: now.Add(core.ttl)}
	if err := s.cfg.Store.AcquireLease(ctx, lease); err != nil {
		return Compiled{}, mapStore(err)
	}
	return Compiled{Lease: lease, Context: core.Context, View: core.View, Report: core.Report}, nil
}

// Prepared is the result of Prepare: Compiled without a lease.
type Prepared struct {
	Context ContextRef
	View    View
	Report  Report
}

// Prepare is Compile without a lease. The raw-send guard uses it at every
// provider attempt to project text that appeared after the case was first
// compiled (retrieved public rulings, tool output, schemas) into the SAME
// case-version vocabulary: known values keep their tokens, new values append,
// and the returned ContextRef names exactly the entries the prepared text may
// use. It has Compile's authorization, policy, staleness and deletion checks.
func (s *Service) Prepare(ctx context.Context, p Principal, sc Scope, purpose Purpose, build func(*Projector) error) (Prepared, error) {
	core, err := s.compile(ctx, p, sc, purpose, build)
	if err != nil {
		return Prepared{}, err
	}
	return Prepared{Context: core.Context, View: core.View, Report: core.Report}, nil
}

type compiledCore struct {
	Context ContextRef
	View    View
	Report  Report
	ttl     time.Duration
}

func (s *Service) compile(ctx context.Context, p Principal, sc Scope, purpose Purpose, build func(*Projector) error) (compiledCore, error) {
	if !purpose.compilesModelProjection() {
		return compiledCore{}, ErrDenied
	}
	pol, err := s.check(ctx, p, sc, purpose)
	if err != nil {
		return compiledCore{}, err
	}
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return compiledCore{}, err
		}
		cur, err := s.currentVersion(ctx, sc)
		if err != nil {
			return compiledCore{}, err
		}
		if cur > sc.SourceVersion {
			return compiledCore{}, ErrStale
		}
		rec, err := s.cfg.Store.GetContext(ctx, sc)
		var base []entry
		var rev uint64
		switch {
		case err == nil:
			if base, err = s.open(rec); err != nil {
				return compiledCore{}, err
			}
			rev = rec.Revision
		case errors.Is(err, ErrNotFound):
		default:
			return compiledCore{}, mapStore(err)
		}
		vocab := newVocabFrom(base)
		proj := newProjector(ctx, vocab, s.cfg.Detector)
		proj.scope = sc
		if err := build(proj); err != nil {
			return compiledCore{}, err
		}
		entries := vocab.snapshotEntries()
		if len(entries) != len(base) || rev == 0 {
			next, err := s.seal(sc, rev+1, entries)
			if err != nil {
				return compiledCore{}, ErrInvalidKey
			}
			if err := s.cfg.Store.PutContext(ctx, next, rev); err != nil {
				if errors.Is(err, ErrConflict) {
					continue
				}
				return compiledCore{}, mapStore(err)
			}
		}
		if again, err := s.currentVersion(ctx, sc); err != nil {
			return compiledCore{}, err
		} else if again > sc.SourceVersion {
			return compiledCore{}, ErrStale
		}
		return compiledCore{Context: ContextRef{Scope: sc, Entries: len(entries)}, View: newView(entries), Report: proj.rep, ttl: pol.LeaseTTL}, nil
	}
	return compiledCore{}, ErrContention
}

// viewFor re-checks everything at send time: authorization, policy and source
// version currency, case existence, and that the context still holds at least
// n entries. It returns the first n entries (the vocabulary is append-only).
func (s *Service) viewFor(ctx context.Context, p Principal, sc Scope, purpose Purpose, n int) (View, error) {
	if n < 0 {
		return View{}, ErrStale // a corrupted or hostile ContextRef or lease, not a panic
	}
	if !purpose.compilesModelProjection() {
		return View{}, ErrDenied
	}
	if _, err := s.check(ctx, p, sc, purpose); err != nil {
		return View{}, err
	}
	cur, err := s.currentVersion(ctx, sc)
	if err != nil {
		return View{}, err
	}
	if cur != sc.SourceVersion {
		return View{}, ErrStale
	}
	rec, err := s.cfg.Store.GetContext(ctx, sc)
	if err != nil {
		return View{}, mapStore(err)
	}
	entries, err := s.open(rec)
	if err != nil {
		return View{}, err
	}
	if n < 0 || len(entries) < n {
		return View{}, ErrStale
	}
	return newView(entries[:n]), nil
}

// OpenLease re-checks everything at send time: the lease exists, is unexpired
// and was granted to this caller; the caller is still authorised; the policy
// and source version are still current; the case still exists. It returns the
// frozen model-facing view the lease granted. Any failure means "do not send".
func (s *Service) OpenLease(ctx context.Context, p Principal, leaseID string) (Lease, View, error) {
	return s.OpenLeaseAt(ctx, p, leaseID, 0)
}

// OpenLeaseAt is OpenLease for an operation whose vocabulary has grown since
// the lease was granted: it performs every OpenLease check and returns a view
// of max(entries, the lease's pinned count) entries. The lease still bounds
// the operation: a released, expired or foreign lease fails.
func (s *Service) OpenLeaseAt(ctx context.Context, p Principal, leaseID string, entries int) (Lease, View, error) {
	l, err := s.cfg.Store.GetLease(ctx, leaseID)
	if err != nil {
		return Lease{}, View{}, mapStore(err)
	}
	if p.Tenant == "" || l.Scope.Tenant != p.Tenant {
		return Lease{}, View{}, ErrNotFound
	}
	if l.Subject != p.Subject {
		return Lease{}, View{}, ErrDenied
	}
	if !s.cfg.Now().Before(l.Expires) {
		_ = s.cfg.Store.DeleteLease(ctx, leaseID)
		return Lease{}, View{}, ErrLeaseExpired
	}
	n := l.Entries
	if entries > n {
		n = entries
	}
	v, err := s.viewFor(ctx, p, l.Scope, l.Purpose, n)
	if err != nil {
		return Lease{}, View{}, err
	}
	return l, v, nil
}

// LeaseContext grants a fresh bounded lease on an EXISTING context (a later
// chat turn, an agent run, a stream), after the same checks OpenContext makes.
// The lease, not an untracked timestamp, is the operation's lifetime: it
// expires after the policy's LeaseTTL, ReleaseLease ends it early, and neither
// touches the saved vocabulary.
func (s *Service) LeaseContext(ctx context.Context, p Principal, ref ContextRef, purpose Purpose) (Lease, error) {
	if !purpose.compilesModelProjection() {
		return Lease{}, ErrDenied
	}
	pol, err := s.check(ctx, p, ref.Scope, purpose)
	if err != nil {
		return Lease{}, err
	}
	if _, err := s.viewFor(ctx, p, ref.Scope, purpose, ref.Entries); err != nil {
		return Lease{}, err
	}
	id, err := opaqueID("ls_")
	if err != nil {
		return Lease{}, ErrStoreUnavailable
	}
	now := s.cfg.Now()
	l := Lease{ID: id, Scope: ref.Scope, Purpose: purpose, Subject: p.Subject, Entries: ref.Entries, Issued: now, Expires: now.Add(pol.LeaseTTL)}
	if err := s.cfg.Store.AcquireLease(ctx, l); err != nil {
		return Lease{}, mapStore(err)
	}
	return l, nil
}

// OpenContext is OpenLease without a lease: it validates a ContextRef (the
// value-free identity Compile returned) at use time and returns the view of
// exactly ref.Entries entries. Caches and later turns use it to confirm a
// stored projection is still current and still theirs before serving it.
// purpose must be a model purpose; a human purpose never gets a model view.
func (s *Service) OpenContext(ctx context.Context, p Principal, ref ContextRef, purpose Purpose) (View, error) {
	return s.viewFor(ctx, p, ref.Scope, purpose, ref.Entries)
}

// ReleaseLease ends a lease early. Only the subject it was granted to, still
// authorised for the case, may release it. The context is untouched.
func (s *Service) ReleaseLease(ctx context.Context, p Principal, leaseID string) error {
	l, err := s.cfg.Store.GetLease(ctx, leaseID)
	if err != nil {
		return mapStore(err)
	}
	if p.Tenant == "" || l.Scope.Tenant != p.Tenant {
		return ErrNotFound
	}
	if l.Subject != p.Subject {
		return ErrDenied
	}
	if releaser, ok := s.cfg.Authorizer.(LeaseReleaseAuthorizer); ok {
		if err := releaser.AuthorizeLeaseRelease(ctx, p, l.Scope, l.Purpose); err != nil {
			if errors.Is(err, ErrDenied) {
				return ErrDenied
			}
			return ErrAuthorizerUnavailable
		}
	} else if err := s.authorize(ctx, p, l.Scope, l.Purpose); err != nil {
		return err
	}
	return mapStore(s.cfg.Store.DeleteLease(ctx, leaseID))
}

// SweepLeases removes expired leases. It is a trusted system job (it spans
// tenants and carries no principal); contexts are never touched.
func (s *Service) SweepLeases(ctx context.Context) (int, error) {
	n, err := s.cfg.Store.DeleteExpiredLeases(ctx, s.cfg.Now())
	return n, mapStore(err)
}

// DeleteCase removes every context and lease of a case and tombstones it, so
// a late compile cannot bring it back. Call it from case deletion and
// retention. The caller needs PurposeMaintenance on the case.
func (s *Service) DeleteCase(ctx context.Context, p Principal, tenant, caseID string) error {
	sc := Scope{Tenant: tenant, Case: caseID, Source: "maintenance", SourceVersion: 1, Policy: PolicyRef{ID: "maintenance", Version: 1}}
	if p.Tenant == "" || p.Subject == "" || p.Tenant != tenant || !idPattern.MatchString(caseID) {
		return ErrDenied
	}
	if err := s.authorize(ctx, p, sc, PurposeMaintenance); err != nil {
		return err
	}
	return mapStore(s.cfg.Store.DeleteCase(ctx, tenant, caseID))
}

// Reseal re-encrypts every context of a case that is not under the current
// key, preserving every token. It is the rotation step; it retries on
// concurrent appends.
func (s *Service) Reseal(ctx context.Context, p Principal, tenant, caseID string) error {
	sc := Scope{Tenant: tenant, Case: caseID, Source: "maintenance", SourceVersion: 1, Policy: PolicyRef{ID: "maintenance", Version: 1}}
	if p.Tenant == "" || p.Subject == "" || p.Tenant != tenant || !idPattern.MatchString(caseID) {
		return ErrDenied
	}
	if err := s.authorize(ctx, p, sc, PurposeMaintenance); err != nil {
		return err
	}
	recs, err := s.cfg.Store.ListCase(ctx, tenant, caseID)
	if err != nil {
		return mapStore(err)
	}
	for _, r := range recs {
		for attempt := 0; ; attempt++ {
			if r.KeyID == s.cfg.Keys.Current {
				break
			}
			if attempt >= maxAttempts {
				return ErrContention
			}
			entries, err := s.open(r)
			if err != nil {
				return err
			}
			next, err := s.seal(r.Scope, r.Revision+1, entries)
			if err != nil {
				return ErrInvalidKey
			}
			err = s.cfg.Store.PutContext(ctx, next, r.Revision)
			if err == nil {
				break
			}
			if !errors.Is(err, ErrConflict) {
				return mapStore(err)
			}
			if r, err = s.cfg.Store.GetContext(ctx, r.Scope); err != nil {
				return mapStore(err)
			}
		}
	}
	return nil
}

// restoreView loads the full, current view of a context for a human restore.
func (s *Service) restoreView(ctx context.Context, p Principal, sc Scope, purpose Purpose) (View, error) {
	if purpose != PurposeHuman {
		return View{}, ErrRestorationDenied
	}
	if _, err := s.check(ctx, p, sc, purpose); err != nil && !errors.Is(err, ErrStale) {
		return View{}, err
	}
	rec, err := s.cfg.Store.GetContext(ctx, sc)
	if err != nil {
		return View{}, mapStore(err)
	}
	entries, err := s.open(rec)
	if err != nil {
		return View{}, err
	}
	return newView(entries), nil
}

// RestoreText replaces tokens in text with the originals, for display to an
// authorised person. It refuses every purpose but PurposeHuman before touching
// the store, and the Authorizer must also grant PurposeHuman on the case. It
// deliberately has no lease form: it returns raw values and must never be
// reachable from model or tool code. A token the context does not hold fails
// with ErrUnknownToken. Restoration works for old policy versions and source
// versions so saved cases and history stay readable; deletion makes it fail.
func (s *Service) RestoreText(ctx context.Context, p Principal, sc Scope, purpose Purpose, text string) (string, error) {
	v, err := s.restoreView(ctx, p, sc, purpose)
	if err != nil {
		return "", err
	}
	return restoreString(v, text)
}

// RestoreProduct restores a projected product graph; see RestoreText.
func (s *Service) RestoreProduct(ctx context.Context, p Principal, sc Scope, purpose Purpose, pr domain.Product) (domain.Product, error) {
	v, err := s.restoreView(ctx, p, sc, purpose)
	if err != nil {
		return domain.Product{}, err
	}
	return mapProduct(pr, restoreMapper{v})
}

// RestoreCase restores a projected case; see RestoreText.
func (s *Service) RestoreCase(ctx context.Context, p Principal, sc Scope, purpose Purpose, c domain.Case) (domain.Case, error) {
	v, err := s.restoreView(ctx, p, sc, purpose)
	if err != nil {
		return domain.Case{}, err
	}
	return mapCase(c, restoreMapper{v})
}
