//go:build windows

package shell

import (
	"os/exec"
	"time"
)

func Group(cmd *exec.Cmd) { cmd.WaitDelay = 5 * time.Second }
