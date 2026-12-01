package txstore_test

import (
	"context"
	"errors"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/confidentialtest"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

func TestDurableFileKVStoreConformance(t *testing.T) {
	confidentialtest.RunStoreSuite(t, func() confidential.Store {
		dir := filepath.Join(t.TempDir(), "private")
		kv, err := txstore.NewFileKV(dir)
		if err != nil {
			info, _ := os.Stat(dir)
			t.Fatalf("new KV: %v directory mode %v", err, info.Mode())
		}
		s, err := txstore.New(kv)
		if err != nil {
			t.Fatal(err)
		}
		return s
	})
}
func TestFileKVRestartPermissionsAndRollback(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private")
	kv, err := txstore.NewFileKV(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = kv.RunTx(ctx, func(tx txstore.Tx) error {
		return tx.Set("metadata", "opaque", txstore.Doc{"value": int64(math.MaxInt64), "sealed": "opaque-encrypted-body"})
	})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := txstore.NewFileKV(dir)
	if err != nil {
		t.Fatal(err)
	}
	d, ok, err := reopened.Get(ctx, "metadata", "opaque")
	if err != nil || !ok || d["value"] != int64(math.MaxInt64) {
		t.Fatalf("restart lost exact integer: %v %v %v", d, ok, err)
	}
	fail := errors.New("abort")
	err = reopened.RunTx(ctx, func(tx txstore.Tx) error {
		if e := tx.Set("metadata", "other", txstore.Doc{"x": "not committed"}); e != nil {
			return e
		}
		return fail
	})
	if !errors.Is(err, fail) {
		t.Fatal(err)
	}
	if _, ok, _ := kv.Get(ctx, "metadata", "other"); ok {
		t.Fatal("aborted transaction persisted")
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("private directory permissions %v %v", info, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("private file permissions %s %v", entry.Name(), info.Mode())
		}
		if entry.Name() != "state.json" && entry.Name() != "lock" {
			t.Fatalf("unexpected identifier/temp file %s", entry.Name())
		}
	}
}
func TestFileKVConcurrentHandlesDoNotLoseTransactions(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private")
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			kv, err := txstore.NewFileKV(dir)
			if err != nil {
				errs <- err
				return
			}
			for range 20 {
				if err = incrementFileCounter(ctx, kv); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	kv, _ := txstore.NewFileKV(dir)
	d, _, err := kv.Get(ctx, "counters", "counter")
	if err != nil || d["value"] != int64(80) {
		t.Fatalf("lost transactions %v %v", d, err)
	}
}
func incrementFileCounter(ctx context.Context, kv txstore.KV) error {
	return kv.RunTx(ctx, func(tx txstore.Tx) error {
		d, ok, err := tx.Get("counters", "counter")
		if err != nil {
			return err
		}
		n := int64(0)
		if ok {
			n = d["value"].(int64)
		}
		return tx.Set("counters", "counter", txstore.Doc{"value": n + 1})
	})
}
func TestFileKVCrossProcessSerialization(t *testing.T) {
	if dir := os.Getenv("PRIVACY_FILEKV_TEST_CHILD"); dir != "" {
		kv, err := txstore.NewFileKV(dir)
		if err != nil {
			t.Fatal(err)
		}
		for range 15 {
			if err = incrementFileCounter(context.Background(), kv); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	dir := filepath.Join(t.TempDir(), "private")
	var cmds []*exec.Cmd
	for range 3 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestFileKVCrossProcessSerialization$")
		cmd.Env = append(os.Environ(), "PRIVACY_FILEKV_TEST_CHILD="+dir)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, cmd)
	}
	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	kv, _ := txstore.NewFileKV(dir)
	d, _, err := kv.Get(context.Background(), "counters", "counter")
	if err != nil || d["value"] != int64(45) {
		t.Fatalf("lost cross-process writes: %v %v", d, err)
	}
}
func TestFileKVRejectsCorruptionAndSymlinks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	kv, err := txstore.NewFileKV(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = kv.RunTx(context.Background(), func(tx txstore.Tx) error { return tx.Set("c", "d", txstore.Doc{"n": int64(1)}) }); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"version":1,"collections":`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = kv.Get(context.Background(), "c", "d"); err == nil {
		t.Fatal("corrupt state became empty database")
	}
	root := t.TempDir()
	target := t.TempDir()
	if err = os.Symlink(target, filepath.Join(root, "private")); err != nil {
		t.Fatal(err)
	}
	if _, err = txstore.NewFileKV(filepath.Join(root, "private")); err == nil {
		t.Fatal("symlink privacy directory accepted")
	}
}
