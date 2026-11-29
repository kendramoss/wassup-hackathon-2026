package confidential

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"
)

// Purpose is why a caller wants a view of a case. The set mirrors the
// caller_purposes frozen in eval/privacy/protocol.json. Only the first two
// compile model projections; only PurposeHuman restores originals.
type Purpose string

const (
	PurposeCustomerWorkflow Purpose = "customer_workflow"
	PurposeMCPModel         Purpose = "mcp_model_audience"
	PurposeHuman            Purpose = "human_application_session"
	PurposePublicQuery      Purpose = "public_external_query"
	PurposeConstantProbe    Purpose = "constant_public_probe"
	// PurposeMaintenance authorises re-sealing and deletion of contexts. It
	// never yields originals or model projections.
	PurposeMaintenance Purpose = "context_maintenance"
)

func (p Purpose) compilesModelProjection() bool {
	return p == PurposeCustomerWorkflow || p == PurposeMCPModel
}

// Principal is the authenticated caller, derived by the server from its own
// authentication (never from a request header). The service never trusts a
// Scope tenant that differs from Principal.Tenant.
type Principal struct{ Tenant, Subject string }

// PolicyRef names one version of a trusted policy.
type PolicyRef struct {
	ID      string
	Version uint32
}

// Scope identifies one case-version context: the tenant, case and source it
// belongs to, the source version (a source edit bumps it) and the policy
// version it was compiled under. Every sealed map is bound to its Scope.
type Scope struct {
	Tenant, Case, Source string
	SourceVersion        uint64
	Policy               PolicyRef
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:\-]{0,127}$`)

// ErrInvalidScope is returned for an empty or malformed scope.
var ErrInvalidScope = errors.New("confidential: invalid scope")

// Validate checks every identifier is a bounded printable ID and the source
// version and policy are set.
func (s Scope) Validate() error {
	for _, v := range []string{s.Tenant, s.Case, s.Source, s.Policy.ID} {
		if !idPattern.MatchString(v) {
			return ErrInvalidScope
		}
	}
	if s.SourceVersion == 0 || s.Policy.Version == 0 {
		return ErrInvalidScope
	}
	return nil
}

// Policy is one trusted, versioned privacy policy. It is created by the
// server (never by a request) and registered in Policies; a Scope can only
// name a registered one. Recipient is the processor the projection is for;
// changing the recipient requires a new version.
type Policy struct {
	ID        string
	Version   uint32
	Recipient string
	LeaseTTL  time.Duration
}

// NewPolicy validates a policy. LeaseTTL must be between one second and an hour.
func NewPolicy(id string, version uint32, recipient string, leaseTTL time.Duration) (Policy, error) {
	if !idPattern.MatchString(id) || !idPattern.MatchString(recipient) || version == 0 {
		return Policy{}, errors.New("confidential: a policy needs an id, a recipient and a version")
	}
	if leaseTTL < time.Second || leaseTTL > time.Hour {
		return Policy{}, errors.New("confidential: lease ttl must be between 1s and 1h")
	}
	return Policy{ID: id, Version: version, Recipient: recipient, LeaseTTL: leaseTTL}, nil
}

// Policies is the registry of trusted policies and their current versions.
// Safe for concurrent use.
type Policies struct {
	mu  sync.RWMutex
	cur map[string]Policy
}

// NewPolicies registers an initial set.
func NewPolicies(ps ...Policy) (*Policies, error) {
	r := &Policies{cur: map[string]Policy{}}
	for _, p := range ps {
		if err := r.Publish(p); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// Publish makes p the current version of its policy. Versions only increase:
// republishing or lowering one is refused, so a policy change always
// invalidates leases and caches bound to the older version.
func (r *Policies) Publish(p Policy) error {
	if p.ID == "" || p.Version == 0 || p.LeaseTTL <= 0 || p.Recipient == "" {
		return errors.New("confidential: incomplete policy")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.cur[p.ID]; ok && p.Version <= old.Version {
		return fmt.Errorf("confidential: policy version must exceed %d", old.Version)
	}
	r.cur[p.ID] = p
	return nil
}

// Current returns the current version of policy id.
func (r *Policies) Current(id string) (Policy, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.cur[id]
	return p, ok
}

// Authorizer decides whether a principal may use a scope for a purpose. The
// service calls it on every compile, lease open, release, restoration and
// maintenance operation; it has no permissive default and a nil Authorizer is
// refused at construction.
//
// The service does NOT know the authoritative state of the world, so the
// Authorizer is where an adapter must establish it from trusted storage, not
// from the request. For every call an implementation must verify that:
//
//   - the principal's tenant owns the case and holds the role the purpose needs
//     (PurposeHuman needs a verified application-session case role);
//   - Scope.Source belongs to Scope.Case (the service only checks identifier
//     syntax);
//   - Scope.SourceVersion is a server-minted version of that source, not
//     greater than the source's current version (otherwise any caller could
//     invent a large version and stale every earlier one);
//   - Scope.Policy.Version is the globally current policy version. Policies in
//     this package is a per-process mirror, not global authority; adapters must
//     load it from the shared source and publish before serving.
//
// A denial must be (or wrap) ErrDenied. Any other error is treated as an
// outage and reported as ErrAuthorizerUnavailable. Both fail closed.
type Authorizer interface {
	Authorize(ctx context.Context, p Principal, s Scope, purpose Purpose) error
}

// LeaseReleaseAuthorizer authorizes only deletion of a subject-owned lease.
// It may accept a stale source after an operation committed its own new input,
// but must still verify principal, tenant, source membership and current access.
// It grants neither a model send nor a view/restoration capability.
type LeaseReleaseAuthorizer interface {
	AuthorizeLeaseRelease(context.Context, Principal, Scope, Purpose) error
}

// Errors. None carries a value from the input.
var (
	ErrDenied            = errors.New("confidential: access denied")
	ErrRestorationDenied = errors.New("confidential: originals are restored only for an authorised human session")
	ErrUntrustedPolicy   = errors.New("confidential: policy is not registered")
	ErrStale             = errors.New("confidential: context, source or policy version is stale or deleted")
	ErrNotFound          = errors.New("confidential: not found")
	ErrLeaseExpired      = errors.New("confidential: lease expired")
	ErrConflict          = errors.New("confidential: concurrent update")
	ErrContention        = errors.New("confidential: too much contention on this context")
	ErrUnknownToken      = errors.New("confidential: unknown or forged token")
	ErrInvalidKey        = errors.New("confidential: sealed context does not open with a loaded key")
	ErrStoreUnavailable  = errors.New("confidential: privacy store unavailable")
	ErrDanglingRef       = errors.New("confidential: a plant reference does not resolve")
	// ErrDeleted is returned by a Store for a deleted case; the service reports
	// it to callers as ErrStale.
	ErrDeleted = errors.New("confidential: case deleted")
)

// Outcome maps an error to the fail-closed outcome names frozen in
// eval/privacy/protocol.json.
func Outcome(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrUnknownToken):
		return "unknown_or_forged_token"
	case errors.Is(err, ErrStale), errors.Is(err, ErrNotFound), errors.Is(err, ErrLeaseExpired), errors.Is(err, ErrDeleted):
		return "stale_or_deleted_context"
	case errors.Is(err, ErrInvalidKey), errors.Is(err, ErrUntrustedPolicy):
		return "invalid_policy_or_key"
	case errors.Is(err, ErrDenied), errors.Is(err, ErrRestorationDenied), errors.Is(err, ErrInvalidScope):
		return "unknown_caller_classification"
	case errors.Is(err, ErrAmbiguousEntity), errors.Is(err, ErrInputTooLarge), errors.Is(err, ErrDanglingRef):
		return "sanitization_failed"
	default:
		return "privacy_service_unavailable"
	}
}
