//go:build unix

package media

import (
	"os/exec"
	"syscall"
)

// setProcessGroup makes the tool a group leader so that a timeout kills any
// helper process it started.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
