//go:build !windows

package desktop

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

func Open(addr, ticket string) error {
	command := "xdg-open"
	if runtime.GOOS == "darwin" {
		command = "/usr/bin/open"
	}
	return exec.Command(command, "http://"+addr+"/#launch="+ticket).Run()
}

func Alert(message string) {
	fmt.Fprintln(os.Stderr, message)
	if runtime.GOOS == "darwin" {
		_ = exec.Command("/usr/bin/osascript", "-e", "on run argv", "-e", `display alert "Breeze" message (item 1 of argv)`, "-e", "end run", message).Run()
	} else if exec.Command("zenity", "--error", "--no-markup", "--title=Breeze", "--text", message).Run() != nil {
		_ = exec.Command("notify-send", "Breeze", message).Run()
	}
}
