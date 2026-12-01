package media_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalContainerSkipNeverInvokesEngine(t *testing.T) {
	runContainerGateWithFakeEngine(t, false)
}

func TestCIContainerGateCannotUseLocalSkip(t *testing.T) {
	runContainerGateWithFakeEngine(t, true)
}

func runContainerGateWithFakeEngine(t *testing.T, ci bool) {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "engine-was-invoked")
	for _, name := range []string{"fake-engine", "docker", "podman"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nprintf 'invoked' > \"$UNDE_ENGINE_SENTINEL\"\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("UNDE_CONTAINER_ENGINE", filepath.Join(dir, "fake-engine"))
	t.Setenv("UNDE_ENGINE_SENTINEL", marker)
	t.Setenv("UNDE_SKIP_CONTAINER_TEST", "1")
	t.Setenv("CI", "")
	if ci {
		t.Setenv("CI", "true")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, runErr := exec.CommandContext(ctx, exe, "-test.run=^TestBuiltBackendImageReadsPrintedDocuments$", "-test.v").CombinedOutput()
	if ctx.Err() != nil {
		t.Fatal("container admission subprocess did not finish")
	}
	_, markerErr := os.Stat(marker)
	if ci {
		if runErr == nil || markerErr != nil || !bytes.Contains(out, []byte("CI has no working docker/podman engine")) {
			t.Fatalf("CI bypassed its mandatory engine gate: error=%v marker=%v output=%s", runErr, markerErr, out)
		}
		return
	}
	if !os.IsNotExist(markerErr) {
		t.Fatalf("explicit local skip invoked a container engine: marker=%v output=%s", markerErr, out)
	}
	if runErr != nil || !bytes.Contains(out, []byte("UNDE_SKIP_CONTAINER_TEST=1")) {
		t.Fatalf("local explicit skip did not run: error=%v output=%s", runErr, out)
	}
}
