//go:build !windows

package desktop

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"
)

func Open(addr, ticket string) error {
	return openTarget("http://" + addr + "/#launch=" + ticket)
}

func openTarget(target string) error {
	command := "xdg-open"
	if runtime.GOOS == "darwin" {
		command = "/usr/bin/open"
	}
	cmd := exec.Command(command, target)
	if err := cmd.Start(); err != nil {
		return err
	}
	// Some file managers keep the launcher running until they are closed.
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		return nil
	}
}

func Alert(message string) {
	fmt.Fprintln(os.Stderr, message)
	if runtime.GOOS == "darwin" {
		_ = exec.Command("/usr/bin/osascript", "-e", "on run argv", "-e", `display alert "Breeze" message (item 1 of argv)`, "-e", "end run", message).Run()
	} else if exec.Command("zenity", "--error", "--no-markup", "--title=Breeze", "--text", message).Run() != nil {
		_ = exec.Command("notify-send", "Breeze", message).Run()
	}
}
