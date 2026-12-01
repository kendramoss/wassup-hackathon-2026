package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
)

var ErrPrivacyStateMissing = errors.New("store: persisted cases require their original durable privacy state")

// PrivacyKV keeps local authority, sealed maps and leases alongside File cases.
// A previously tokenized case without its database is not recoverable by
// guessing originals: refuse startup rather than silently making a new map.
func (f *File) PrivacyKV() (*txstore.FileKV, error) {
	dir := filepath.Join(f.dir, ".privacy")
	if _, err := os.Lstat(filepath.Join(dir, "state.json")); errors.Is(err, os.ErrNotExist) {
		cases, err := f.List(context.Background())
		if err != nil {
			return nil, err
		}
		for _, c := range cases {
			b, err := json.Marshal(c)
			if err != nil {
				return nil, ErrPrivacyStateMissing
			}
			if confidential.TokenPattern.Match(b) {
				return nil, ErrPrivacyStateMissing
			}
		}
	} else if err != nil {
		return nil, txstore.ErrFileState
	}
	return txstore.NewFileKV(dir)
}
