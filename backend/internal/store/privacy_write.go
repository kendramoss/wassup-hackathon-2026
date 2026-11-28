package store

import (
	"context"
	"errors"
)

var ErrPrivacySourceChanged = errors.New("store: privacy source changed or unavailable")

type privacyWriteKey struct{}
type privacyWrite struct {
	caseID   string
	version  uint64
	validate func(context.Context) error
}

// WithPrivacyWrite binds a slow workflow's write to its original case input
// revision. Stores compare the revision inside their normal write transaction.
func WithPrivacyWrite(ctx context.Context, caseID string, version uint64, validate func(context.Context) error) context.Context {
	return context.WithValue(ctx, privacyWriteKey{}, privacyWrite{caseID, version, validate})
}
func checkPrivacyWrite(ctx context.Context, id string) error {
	g, ok := ctx.Value(privacyWriteKey{}).(privacyWrite)
	if ok && g.caseID == id && g.validate != nil {
		return g.validate(ctx)
	}
	return nil
}
func comparePrivacyWrite(ctx context.Context, id string, version uint64) error {
	g, ok := ctx.Value(privacyWriteKey{}).(privacyWrite)
	if ok && g.caseID == id && g.version != version {
		return ErrPrivacySourceChanged
	}
	return nil
}

// PrivacyDeleteHooks is implemented by case stores. The server installs the
// tombstone hook before exposing routes or retention jobs.
type PrivacyDeleteHooks interface {
	SetPrivacyDeleteHook(func(context.Context, string) error)
}

func (m *Memory) SetPrivacyDeleteHook(h func(context.Context, string) error)    { m.privacyDelete = h }
func (f *Firestore) SetPrivacyDeleteHook(h func(context.Context, string) error) { f.privacyDelete = h }
func (f *File) SetPrivacyDeleteHook(h func(context.Context, string) error)      { f.privacyDelete = h }
