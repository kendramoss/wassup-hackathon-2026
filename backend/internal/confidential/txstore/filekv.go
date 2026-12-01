package txstore

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

const maxFileKVBytes = 64 << 20
const maxFileKVDocuments = 50000

var ErrFileState = errors.New("txstore: durable local privacy state unavailable or invalid")

// FileKV serializes local transactions across processes with an advisory lock
// and commits a bounded snapshot with fsync + atomic replacement. Context
// bodies are sealed by confidential.Service; this layer never stores originals
// or chooses keys. Cloud Run must use the shared Firestore implementation.
type FileKV struct{ dir string }
type fileState struct {
	Version     int                       `json:"version"`
	Collections map[string]map[string]Doc `json:"collections"`
}

func NewFileKV(dir string) (*FileKV, error) {
	if dir == "" {
		return nil, ErrFileState
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, ErrFileState
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, ErrFileState
	}
	k := &FileKV{dir: dir}
	if err = k.withState(context.Background(), false, func(*fileState) error { return nil }); err != nil {
		return nil, err
	}
	return k, nil
}
func (k *FileKV) lock(ctx context.Context) (*os.File, error) {
	fd, err := unix.Open(filepath.Join(k.dir, "lock"), unix.O_RDWR|unix.O_CREAT|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, ErrFileState
	}
	f := os.NewFile(uintptr(fd), "privacy lock")
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		f.Close()
		return nil, ErrFileState
	}
	wait, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for {
		err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN) {
			f.Close()
			return nil, ErrFileState
		}
		timer := time.NewTimer(5 * time.Millisecond)
		select {
		case <-wait.Done():
			timer.Stop()
			f.Close()
			return nil, wait.Err()
		case <-timer.C:
		}
	}
}
func (k *FileKV) withState(ctx context.Context, write bool, fn func(*fileState) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	lock, err := k.lock(ctx)
	if err != nil {
		return err
	}
	defer lock.Close()
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	state, err := k.load()
	if err != nil {
		return err
	}
	if err = fn(state); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if write {
		return k.save(state)
	}
	return nil
}
func (k *FileKV) load() (*fileState, error) {
	f, err := os.OpenFile(filepath.Join(k.dir, "state.json"), os.O_RDONLY|unix.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return &fileState{Version: 1, Collections: map[string]map[string]Doc{}}, nil
	}
	if err != nil {
		return nil, ErrFileState
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxFileKVBytes {
		return nil, ErrFileState
	}
	decoder := json.NewDecoder(io.LimitReader(f, maxFileKVBytes+1))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	var state fileState
	if err = decoder.Decode(&state); err != nil || state.Version != 1 || state.Collections == nil {
		return nil, ErrFileState
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, ErrFileState
	}
	count := 0
	for col, docs := range state.Collections {
		if !fileID(col) {
			return nil, ErrFileState
		}
		for id, doc := range docs {
			count++
			if count > maxFileKVDocuments || !fileID(id) || doc == nil {
				return nil, ErrFileState
			}
			for field, value := range doc {
				if !fileID(field) {
					return nil, ErrFileState
				}
				switch x := value.(type) {
				case json.Number:
					n, e := x.Int64()
					if e != nil {
						return nil, ErrFileState
					}
					doc[field] = n
				case string, bool:
				default:
					return nil, ErrFileState
				}
			}
		}
	}
	return &state, nil
}
func (k *FileKV) save(state *fileState) error {
	b, err := json.Marshal(state)
	if err != nil || len(b) > maxFileKVBytes {
		return ErrFileState
	}
	f, err := os.CreateTemp(k.dir, "state-")
	if err != nil {
		return ErrFileState
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return ErrFileState
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return ErrFileState
	}
	if err = f.Close(); err != nil {
		return ErrFileState
	}
	if err = os.Rename(name, filepath.Join(k.dir, "state.json")); err != nil {
		return ErrFileState
	}
	dir, err := os.Open(k.dir)
	if err != nil {
		return ErrFileState
	}
	defer dir.Close()
	if err = dir.Sync(); err != nil {
		return ErrFileState
	}
	return nil
}
func fileID(s string) bool {
	if len(s) == 0 || len(s) > 256 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' || r == ':') {
			return false
		}
	}
	return true
}
