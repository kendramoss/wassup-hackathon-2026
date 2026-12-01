package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"time"
)

// errUnavailable marks a tool that cannot run at all (as opposed to one that
// ran and failed on this input).
var errUnavailable = errors.New("tool unavailable")

var errOutputLimit = errors.New("tool output limit")

type runSpec struct {
	Path      string
	Args      []string
	Dir       string
	Stdin     []byte
	MaxStdout int
	// MergeStderr reads version banners that tools print to stderr.
	MergeStderr bool
}

// runner runs one native tool. The production runner never uses a shell, a
// caller-chosen environment or a caller-chosen flag.
type runner interface {
	Run(ctx context.Context, s runSpec) ([]byte, error)
}

type execRunner struct{}

// limitedWriter stops a tool that writes more than its allowance.
type limitedWriter struct {
	buf    bytes.Buffer
	max    int
	cancel context.CancelFunc
	over   bool
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.max {
		w.over = true
		w.cancel()
		return 0, errOutputLimit
	}
	return w.buf.Write(p)
}

func (execRunner) Run(ctx context.Context, s runSpec) ([]byte, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Path, s.Args...)
	cmd.Dir = s.Dir
	// A minimal fixed environment: no inherited credentials, proxies, library
	// paths or locale. HOME and TMPDIR point at the private directory.
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin:/opt/homebrew/bin", "LC_ALL=C", "LANG=C",
		"HOME=" + s.Dir, "TMPDIR=" + s.Dir, "OMP_THREAD_LIMIT=1", "OMP_NUM_THREADS=1", "OPENBLAS_NUM_THREADS=1"}
	if v := os.Getenv("TESSDATA_PREFIX"); v != "" {
		cmd.Env = append(cmd.Env, "TESSDATA_PREFIX="+v)
	}
	if s.Stdin != nil {
		cmd.Stdin = bytes.NewReader(s.Stdin)
	}
	out := &limitedWriter{max: s.MaxStdout, cancel: cancel}
	cmd.Stdout = out
	cmd.Stderr = &limitedWriter{max: 64 << 10, cancel: func() {}}
	if s.MergeStderr {
		cmd.Stderr = out
	}
	cmd.WaitDelay = 2 * time.Second
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, errUnavailable
	}
	err := cmd.Wait()
	if out.over {
		return nil, errOutputLimit
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("tool failed")
	}
	return out.buf.Bytes(), nil
}
