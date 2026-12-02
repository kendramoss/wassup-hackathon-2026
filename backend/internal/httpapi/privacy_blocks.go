package httpapi

import (
	"errors"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

const (
	fileGoneMessage   = "Your file is no longer stored. Upload it again, or check the table as it is."
	startAgainMessage = "This check could not be prepared safely. Start a new check."
)

// errSourceGone marks a stored file the request names that is expired,
// missing or not the caller's: the user is told to upload it again.
var errSourceGone = errors.New("privacy source is no longer available")

// privacyBlocks are the privacy refusals a request can hit, in the order they
// are matched. Each logs its reason (a fixed label, never a value) and tells
// the user what to do next (#1238).
var privacyBlocks = []struct {
	err     error
	reason  string
	message string
}{
	{errSourceGone, "source_gone", fileGoneMessage},
	{confidential.ErrLeaseExpired, "lease_expired", fileGoneMessage},
	{confidential.ErrStale, "stale", fileGoneMessage},
	{store.ErrPrivacySourceChanged, "source_changed", fileGoneMessage},
	{confidential.ErrNotFound, "not_found", "This check is no longer stored. Start a new check."},
	{confidential.ErrDeleted, "deleted", "This product was deleted. Start a new check."},
	{confidential.ErrAmbiguousEntity, "ambiguous_entity", "A name in your text reads like a country. Reword it and try again."},
	{confidential.ErrDanglingRef, "dangling_ref", "A part or step names a plant that is not in the list. Fix the plant and try again."},
	{confidential.ErrInputTooLarge, "input_too_large", "This is too long to check. Shorten it and try again."},
	{confidential.ErrUnknownToken, "unknown_token", startAgainMessage},
	{confidential.ErrDenied, "denied", startAgainMessage},
	{confidential.ErrInvalidScope, "invalid_scope", startAgainMessage},
	{confidential.ErrUntrustedPolicy, "untrusted_policy", startAgainMessage},
}

func privacyBlockReasons() []string {
	out := make([]string, len(privacyBlocks))
	for i, b := range privacyBlocks {
		out[i] = b.reason
	}
	return out
}

// isPrivacyBlockMessage reports whether m is one of the fixed, value-free
// messages above, which may pass the privacy output boundary as they are.
func isPrivacyBlockMessage(m string) bool {
	for _, b := range privacyBlocks {
		if m == b.message {
			return true
		}
	}
	return false
}
