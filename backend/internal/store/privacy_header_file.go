package store

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
)

// PrivacyHeader decodes only authorization metadata, not source strings.
func (f *File) PrivacyHeader(_ context.Context, id string) (PrivacyHeader, error) {
	p, err := f.path(id)
	if err != nil {
		return PrivacyHeader{}, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return PrivacyHeader{}, ErrNotFound
	}
	if err != nil {
		return PrivacyHeader{}, err
	}
	var v struct {
		ID        string `json:"id"`
		Owner     string `json:"owner"`
		Workspace string `json:"workspace"`
		Pinned    bool   `json:"pinned"`
		Region    string `json:"data_region"`
		Version   uint64 `json:"privacy_source_version"`
	}
	if err = json.Unmarshal(b, &v); err != nil {
		return PrivacyHeader{}, err
	}
	return PrivacyHeader{ID: v.ID, Owner: v.Owner, Workspace: v.Workspace, Pinned: v.Pinned, DataRegion: v.Region, SourceVersion: v.Version}, nil
}
