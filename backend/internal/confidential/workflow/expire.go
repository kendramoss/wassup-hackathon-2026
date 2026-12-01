package workflow

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
)

// claimExpiredPending compares the sweep snapshot with the CURRENT source in
// the same transaction that tombstones its root. Renewal/attachment invalidates
// the claim, including when it commits after the sweep's case-header read.
func (a *Authority) claimExpiredPending(ctx context.Context, sourceID string, snapshot txstore.Doc) (bool, error) {
	claimed := false
	err := a.kv.RunTx(ctx, func(tx txstore.Tx) error {
		claimed = false
		caseID, ok := snapshot["case"].(string)
		if !ok {
			return confidential.ErrStale
		}
		root, ok, err := tx.Get(roots, id(caseID))
		if err != nil {
			return err
		}
		if !ok {
			return confidential.ErrStale
		}
		current, ok, err := tx.Get(heads, sourceID)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if current["version"] != snapshot["version"] || current["expires"] != snapshot["expires"] || current["pending"] != true || current["tenant"] != snapshot["tenant"] {
			return nil
		}
		expires, ok := number(current, "expires")
		if !ok {
			return confidential.ErrStale
		}
		if expires > a.now().UnixNano() {
			return nil
		}
		root["deleted"] = true
		if err = tx.Set(roots, id(caseID), root); err != nil {
			return err
		}
		claimed = true
		return nil
	})
	return claimed, err
}
