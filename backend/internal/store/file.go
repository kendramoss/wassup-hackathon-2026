package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// File stores one JSON file per case in a directory, so cases survive a
// restart (local runs; on Cloud Run the disk is per-instance and temporary
// until Firestore replaces it, D25). Writes are atomic (temp file + rename).
type File struct {
	privacyDelete func(context.Context, string) error
	dir           string
	mu            sync.RWMutex
}

var caseIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// NewFile returns a store in dir, creating it if needed.
func NewFile(dir string) (*File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return &File{dir: dir}, nil
}

func (f *File) path(id string) (string, error) {
	if !caseIDPattern.MatchString(id) {
		return "", ErrNotFound
	}
	return filepath.Join(f.dir, id+".json"), nil
}

// Put implements Cases.
func (f *File) Put(ctx context.Context, c Case) error {
	if err := checkPrivacyWrite(ctx, c.ID); err != nil {
		return err
	}
	p, err := f.path(c.ID)
	if err != nil {
		return ErrNotFound
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	oldBytes, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		if err = comparePrivacyWrite(ctx, c.ID, 0); err != nil {
			return err
		}
		c.PrivacySourceVersion = 1
	} else if err != nil {
		return err
	} else {
		var old Case
		if err = json.Unmarshal(oldBytes, &old); err != nil {
			return err
		}
		if err = comparePrivacyWrite(ctx, c.ID, old.PrivacySourceVersion); err != nil {
			return err
		}
		c.PrivacySourceVersion = nextPrivacyVersion(old, c)
	}
	b, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("store: encode case: %w", err)
	}
	tmp := p + ".tmp"
	if err = os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Update implements Cases. The write lock is held across the read, fn, and rename.
func (f *File) Update(ctx context.Context, id string, fn func(*Case) error) (Case, error) {
	if err := checkPrivacyWrite(ctx, id); err != nil {
		return Case{}, err
	}
	p, err := f.path(id)
	if err != nil {
		return Case{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return Case{}, ErrNotFound
	}
	if err != nil {
		return Case{}, fmt.Errorf("store: read %s: %w", id, err)
	}
	var c Case
	if err := json.Unmarshal(b, &c); err != nil {
		return Case{}, fmt.Errorf("store: decode %s: %w", id, err)
	}
	if err := comparePrivacyWrite(ctx, id, c.PrivacySourceVersion); err != nil {
		return Case{}, err
	}
	v, digest := c.PrivacySourceVersion, PrivacySourceDigest(c)
	if err := fn(&c); err != nil {
		return Case{}, err
	}
	c.PrivacySourceVersion = v
	if c.PrivacySourceVersion == 0 {
		c.PrivacySourceVersion = 1
	}
	if digest != PrivacySourceDigest(c) {
		c.PrivacySourceVersion++
	}
	b, err = json.Marshal(c)
	if err != nil {
		return Case{}, fmt.Errorf("store: encode %s: %w", id, err)
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return Case{}, fmt.Errorf("store: write %s: %w", id, err)
	}
	if err := os.Rename(tmp, p); err != nil {
		return Case{}, err
	}
	return c, nil
}

// Get implements Cases.
func (f *File) Get(_ context.Context, id string) (Case, error) {
	p, err := f.path(id)
	if err != nil {
		return Case{}, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return Case{}, ErrNotFound
	}
	if err != nil {
		return Case{}, fmt.Errorf("store: read %s: %w", id, err)
	}
	var c Case
	if err := json.Unmarshal(b, &c); err != nil {
		return Case{}, fmt.Errorf("store: decode %s: %w", id, err)
	}
	return c, nil
}

// List implements Cases.
func (f *File) List(ctx context.Context) ([]Case, error) {
	f.mu.RLock()
	files, err := filepath.Glob(filepath.Join(f.dir, "*.json"))
	f.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	out := make([]Case, 0, len(files))
	for _, p := range files {
		id := filepath.Base(p)
		c, err := f.Get(ctx, id[:len(id)-len(".json")])
		if err != nil {
			continue // skip a corrupt file rather than failing the list
		}
		out = append(out, c)
	}
	sortNewest(out)
	return out, nil
}

// Delete implements Cases.
func (f *File) Delete(ctx context.Context, id string) error {
	if f.privacyDelete != nil {
		if err := f.privacyDelete(ctx, id); err != nil {
			return err
		}
	}
	p, err := f.path(id)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := os.Remove(p); errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("store: delete %s: %w", id, err)
	}
	return nil
}

var _ Cases = (*File)(nil)
