package enforce

import (
	"errors"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

// ErrBlocked is the base of every refusal this package makes. A blocked send
// is never retried and never answered by a fallback model: it matches no
// llm retry or fallback rule.
var ErrBlocked = errors.New("privacy: request blocked before any external send")

// Error is a refusal. Its text is FIXED: it never carries a value from the
// request, a token, a scope or a store message.
type Error struct {
	outcome string // one of the frozen fail_closed_outcomes
	reason  string // short fixed phrase, for operators
	cause   error
}

func blocked(outcome, reason string, cause error) *Error {
	return &Error{outcome: outcome, reason: reason, cause: cause}
}

func (e *Error) Error() string {
	return "privacy: request blocked (" + e.outcome + ": " + e.reason + ")"
}

// Unwrap lets errors.Is match both ErrBlocked and the typed core error.
func (e *Error) Unwrap() []error {
	if e.cause == nil {
		return []error{ErrBlocked}
	}
	return []error{ErrBlocked, e.cause}
}

// Outcome is the frozen fail-closed outcome name.
func (e *Error) Outcome() string { return e.outcome }

// LogClass is the closed error class the safe logger records (never the text).
func (e *Error) LogClass() string {
	if e.PrivacyStatus() == 422 {
		return "privacy_blocked"
	}
	return "privacy_unavailable"
}

// PrivacyCode and PrivacyStatus let the HTTP layer answer without importing
// this package: 503 when the privacy service or caller wiring is unavailable
// (retry later), 422 when this input cannot be sent safely.
func (e *Error) PrivacyCode() string { return e.outcome }

// PrivacyStatus is the HTTP status for the refusal.
func (e *Error) PrivacyStatus() int {
	switch e.outcome {
	case "sanitization_failed", "unsafe_or_unreadable_media", "unknown_or_forged_token":
		return 422
	}
	return 503
}

// PublicMessage is a fixed, value-free sentence for API clients.
func (e *Error) PublicMessage() string {
	switch e.PrivacyStatus() {
	case 422:
		return "this input could not be prepared safely, so nothing was sent to a model"
	}
	return "privacy protection is unavailable, so nothing was sent to a model; try again later"
}

// fromCore maps a confidential error to a refusal.
func fromCore(err error) *Error {
	return blocked(confidential.Outcome(err), "privacy core refused", err)
}

var (
	errNoOperation = blocked("unknown_caller_classification", "no trusted operation is bound to this call", nil)
	errPurpose     = blocked("unknown_caller_classification", "this purpose may not send to a model", nil)
	errMedia       = blocked("unsafe_or_unreadable_media", "raw media bytes are never sent; prepared text only", nil)
	errProtocol    = blocked("sanitization_failed", "a protocol field is not a safe identifier", nil)
	errSignature   = blocked("sanitization_failed", "a provider signature has no provenance in this context", nil)
	errLeft        = blocked("sanitization_failed", "a known confidential value remained after projection", nil)
	errNotPublic   = blocked("sanitization_failed", "a public-purpose request contains detectable private data", nil)
	errTooLarge    = blocked("sanitization_failed", "the request is too large to check", nil)
)

func asErr(err error, target **Error) bool { return errors.As(err, target) }
