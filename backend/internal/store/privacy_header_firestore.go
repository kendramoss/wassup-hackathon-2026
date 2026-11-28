package store

import (
	"cloud.google.com/go/firestore"
	"context"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// PrivacyHeader reads authorization metadata without decompressing case data.
// Legacy documents lack a source version and remain version zero until their
// next transactionally versioned write. Private text is never read here.
func (f *Firestore) PrivacyHeader(ctx context.Context, id string) (PrivacyHeader, error) {
	if !caseIDPattern.MatchString(id) {
		return PrivacyHeader{}, ErrNotFound
	}
	snap, err := f.col.Doc(id).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return PrivacyHeader{}, ErrNotFound
	}
	if err != nil {
		return PrivacyHeader{}, err
	}
	return privacySnapshotHeader(snap)
}
func privacySnapshotHeader(snap *firestore.DocumentSnapshot) (PrivacyHeader, error) {
	d := snap.Data()
	h := PrivacyHeader{ID: snap.Ref.ID}
	h.Owner, _ = d["owner"].(string)
	h.Workspace, _ = d["workspace"].(string)
	h.Pinned, _ = d["pinned"].(bool)
	h.DataRegion, _ = d["data_region"].(string)
	if v, ok := d["privacy_source_version"].(int64); ok && v > 0 {
		h.SourceVersion = uint64(v)
	}
	return h, nil
}
