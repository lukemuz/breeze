//go:build !windows

package workers

import (
	"os/exec"
	"syscall"
	"time"
)

// configureProcess runs the worker in its own process group so cancel and
// shutdown stop the whole tree (CLIs spawn their own children).
func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
	cmd.WaitDelay = 5 * time.Second
}
