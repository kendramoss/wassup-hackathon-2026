package confidential

import (
	"context"
	"time"
)

// Record is one sealed case-version context as a Store holds it. Sealed is an
// envelope.Sealer value bound (as AAD) to Scope, Revision and KeyID, so a
// record copied to another scope, case, tenant or revision does not open.
type Record struct {
	Scope    Scope
	Revision uint64
	KeyID    string
	Sealed   string
}

// Lease is a short-lived grant to use one context for one send or tool turn.
// It carries no values. Entries pins how many vocabulary entries (the
// vocabulary is append-only) the holder may see, so concurrent votes sharing
// a lease share one frozen map even as the context grows.
type Lease struct {
	ID      string
	Scope   Scope
	Purpose Purpose
	Subject string
	Entries int
	Issued  time.Time
	Expires time.Time
}

// Store persists sealed contexts and leases. Implementations (a database, the
// shared runtime store) must provide these exact atomic semantics; the
// conformance suite in package confidentialtest checks them.
//
//   - GetContext returns ErrNotFound if absent and ErrDeleted if the case was
//     deleted. It never returns another scope's record.
//   - PutContext is compare-and-set: it succeeds only if the stored revision
//     equals expect (0 means "must not exist") and rec.Revision == expect+1;
//     otherwise ErrConflict. It returns ErrDeleted for a deleted case and must
//     never recreate one.
//   - ListCase returns every context of one tenant's case (all source
//     versions), ErrDeleted if the case was deleted, and nothing from another
//     tenant.
//   - DeleteCase atomically removes the case's contexts and leases and leaves a
//     tombstone for (tenant, case): afterwards PutContext, AcquireLease and
//     reads fail with ErrDeleted. Deleting twice succeeds.
//   - AcquireLease atomically verifies the lease's context exists and the case
//     is not deleted, then stores the lease. It returns ErrNotFound or
//     ErrDeleted otherwise. Context existence and lease creation must not be
//     separable by a concurrent DeleteCase.
//   - GetLease returns ErrNotFound if absent; DeleteLease is idempotent.
//   - DeleteExpiredLeases removes leases whose Expires is not after before.
//
// Any other failure should be returned wrapped so Outcome reports it as
// privacy_service_unavailable.
type Store interface {
	GetContext(ctx context.Context, s Scope) (Record, error)
	PutContext(ctx context.Context, rec Record, expect uint64) error
	ListCase(ctx context.Context, tenant, caseID string) ([]Record, error)
	DeleteCase(ctx context.Context, tenant, caseID string) error
	AcquireLease(ctx context.Context, l Lease) error
	GetLease(ctx context.Context, id string) (Lease, error)
	DeleteLease(ctx context.Context, id string) error
	DeleteExpiredLeases(ctx context.Context, before time.Time) (int, error)
}
