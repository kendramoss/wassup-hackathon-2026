package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// PrivacyHeader contains authority metadata only, never source text or a map.
type PrivacyHeader struct {
	ID, Owner, Workspace, DataRegion string
	Pinned                           bool
	Pending                          bool
	SourceVersion                    uint64
}
type PrivacyHeaders interface {
	PrivacyHeader(context.Context, string) (PrivacyHeader, error)
}

func headerOf(c Case) PrivacyHeader {
	return PrivacyHeader{ID: c.ID, Owner: c.Owner, Workspace: c.Workspace, DataRegion: c.DataRegion, Pinned: c.Pinned, SourceVersion: c.PrivacySourceVersion}
}

// PrivacySourceDigest covers user-supplied inputs, including chat questions,
// separately from outputs and timestamps. It is internal authority metadata,
// not an external cache key or an anonymized identifier.
func PrivacySourceDigest(c Case) string {
	questions := make([]string, len(c.Chat))
	for i, t := range c.Chat {
		questions[i] = t.Question
	}
	suppliers := append([]SupplierRequest(nil), c.SupplierRequests...)
	for i := range suppliers {
		suppliers[i].FirstViewedAt = nil
		suppliers[i].CreatedAt = time.Time{}
		suppliers[i].CreatedBy = ""
		suppliers[i].TokenHash = ""
	}
	b, _ := json.Marshal(struct {
		Facts, OriginalFacts, Family, Date string
		Inputs                             any
		Questions                          []string
		Suppliers                          []SupplierRequest
	}{
		c.Facts, c.OriginalFacts, c.Family, c.Date, struct{ Product, Exclude, Japan, Jurisdiction, Answers, OriginFacts, FamilyFacts, Economics, Origin any }{c.Product, c.Exclude, c.Japan, c.Jurisdiction, c.Answers, c.OriginFacts, c.FamilyFacts, c.Economics, c.CurrentOrigin}, questions, suppliers})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func nextPrivacyVersion(old, next Case) uint64 {
	v := old.PrivacySourceVersion
	if v == 0 {
		v = 1
	}
	if PrivacySourceDigest(old) != PrivacySourceDigest(next) {
		v++
	}
	return v
}
func (m *Memory) PrivacyHeader(_ context.Context, id string) (PrivacyHeader, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.cases[id]
	if !ok {
		return PrivacyHeader{}, ErrNotFound
	}
	return headerOf(c), nil
}
