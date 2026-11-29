//go:build !unix

package media

import "os/exec"

func setProcessGroup(cmd *exec.Cmd) {}
