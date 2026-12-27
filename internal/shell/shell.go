// Package shell runs commands for a model, cut off from the rest of the
// computer where the system allows it.
package shell

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	DefaultTimeout = 2 * time.Minute
	MaxTimeout     = 10 * time.Minute
	// keep is how much of each end of a long output survives.
	keep = 10_000
)

// Command is one line for the shell.
type Command struct {
	Dir, Text string
	Timeout   time.Duration
	// Sandbox allows writing only in Dir, hides the home folder and turns
	// the network off.
	Sandbox bool
	// Cache is a directory that stands in for ~/.cache in the sandbox, so
	// builds stay fast without touching the real one.
	Cache string
	// Hide lists more directories the sandbox must not see. Look lists some it
	// may read.
	Hide, Look []string
	// OnOutput receives periodic tails of combined stdout/stderr while running.
	OnOutput func(tail string)
}

type Result struct {
	Output   string
	Exit     int
	TimedOut bool
}

func (r Result) String() string {
	status := fmt.Sprintf("exit %d", r.Exit)
	if r.TimedOut {
		status = "stopped at the time limit"
	}
	if r.Output == "" {
		return "[" + status + ", no output]"
	}
	return strings.TrimRight(r.Output, "\n") + "\n[" + status + "]"
}

// Sandboxed reports whether this computer can isolate commands. Some systems
// ship bubblewrap but forbid the namespaces it needs, so try it once.
var Sandboxed = sync.OnceValue(func() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	path, err := exec.LookPath("bwrap")
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, "--unshare-all", "--die-with-parent", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "true").Run() == nil
})

// toolchains are the places in a home folder that hold programs and packages
// rather than personal files. Nothing else there is visible in the sandbox.
var toolchains = []string{
	".local/bin", ".local/share/mise", ".local/state/mise", ".config/mise", ".local/share/uv", ".local/share/pnpm",
	"go", ".cargo/bin", ".cargo/registry", ".cargo/git", ".rustup", ".nvm", ".volta", ".bun", ".deno", ".pyenv", ".rbenv", ".sdkman", ".asdf",
	".gitconfig", ".config/git",
}

func sandboxArgs(c Command, home string) []string {
	args := []string{
		"--unshare-all", "--die-with-parent", "--new-session",
		"--ro-bind", "/", "/",
		"--dev", "/dev", "--proc", "/proc",
		// Sockets here lead to the desktop session, containers and other
		// programs that would run a command outside the sandbox.
		"--tmpfs", "/run", "--tmpfs", "/tmp", "--tmpfs", "/var/tmp",
	}
	if home != "" {
		args = append(args, "--tmpfs", home)
		for _, name := range toolchains {
			path := filepath.Join(home, name)
			args = append(args, "--ro-bind-try", path, path)
		}
		if c.Cache != "" {
			args = append(args, "--bind", c.Cache, filepath.Join(home, ".cache"))
		}
	}
	for _, dir := range c.Hide {
		if rel, err := filepath.Rel(home, dir); home != "" && err == nil && filepath.IsLocal(rel) {
			continue // Already hidden with the rest of the home folder.
		}
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			args = append(args, "--tmpfs", dir)
		}
	}
	args = append(args, "--bind", c.Dir, c.Dir)
	// A hook or setting written here would run later, outside the sandbox.
	git := filepath.Join(c.Dir, ".git")
	args = append(args, "--ro-bind-try", git, git)
	for _, dir := range c.Look {
		args = append(args, "--ro-bind-try", dir, dir)
	}
	return append(args, "--chdir", c.Dir)
}

// environment leaves out what Breeze itself was started with, and anything
// that looks like a credential when the command runs unasked.
func environment(sandbox bool) []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(strings.ToUpper(kv), "=")
		if strings.HasPrefix(name, "BREEZE_") || name == "OPENROUTER_API_KEY" {
			return true
		}
		return sandbox && slices.ContainsFunc([]string{"KEY", "TOKEN", "SECRET", "PASSWORD", "CREDENTIAL", "_SOCK", "DBUS_"}, func(s string) bool { return strings.Contains(name, s) })
	})
}

// Run executes a command and returns what it printed. A command that fails is
// a result, not an error.
func Run(ctx context.Context, c Command) (Result, error) {
	if strings.TrimSpace(c.Text) == "" {
		return Result{}, errors.New("enter a command")
	}
	sh, err := exec.LookPath("bash")
	if err != nil {
		if sh, err = exec.LookPath("sh"); err != nil {
			return Result{}, errors.New("no shell found on this computer")
		}
	}
	args := []string{"-c", c.Text}
	if c.Sandbox {
		if !Sandboxed() {
			return Result{}, errors.New("this computer cannot sandbox commands")
		}
		home, _ := os.UserHomeDir()
		if c.Cache != "" {
			if err := os.MkdirAll(c.Cache, 0700); err != nil {
				return Result{}, err
			}
		}
		args = append(append(sandboxArgs(c, home), "--", sh), args...)
		if sh, err = exec.LookPath("bwrap"); err != nil {
			return Result{}, err
		}
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	limited, cancel := context.WithTimeout(ctx, min(timeout, MaxTimeout))
	defer cancel()
	cmd := exec.CommandContext(limited, sh, args...)
	cmd.Dir, cmd.Env = c.Dir, append(environment(c.Sandbox), "TERM=dumb", "NO_COLOR=1", "GIT_TERMINAL_PROMPT=0", "PAGER=cat")
	var out ends
	cmd.Stdout, cmd.Stderr = &out, &out
	Group(cmd)
	var stopTail chan struct{}
	var tailDone chan struct{}
	if c.OnOutput != nil {
		stopTail, tailDone = make(chan struct{}), make(chan struct{})
		go func() {
			defer close(tailDone)
			ticker := time.NewTicker(350 * time.Millisecond)
			defer ticker.Stop()
			last := 0
			for {
				select {
				case <-stopTail:
					return
				case <-ticker.C:
					if total, tail := out.Snapshot(1200); total > last && tail != "" {
						last = total
						c.OnOutput(tail)
					}
				}
			}
		}()
	}
	err = cmd.Run()
	if stopTail != nil {
		close(stopTail)
		<-tailDone
	}
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	r := Result{Output: out.String(), TimedOut: limited.Err() != nil}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		r.Exit = exit.ExitCode()
	case err != nil && !r.TimedOut && !errors.Is(err, exec.ErrWaitDelay):
		return Result{}, fmt.Errorf("could not run the command: %w", err)
	}
	return r, nil
}

// ends keeps the start and end of a stream. Errors are usually at one of them.
type ends struct {
	mu         sync.Mutex
	head, tail []byte
	total      int
}

func (e *ends) Write(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := len(p)
	e.total += n
	if room := keep - len(e.head); room > 0 {
		take := min(room, len(p))
		e.head = append(e.head, p[:take]...)
		p = p[take:]
	}
	e.tail = append(e.tail, p...)
	if len(e.tail) > 2*keep {
		e.tail = append(e.tail[:0], e.tail[len(e.tail)-keep:]...)
	}
	return n, nil
}

// Snapshot returns the total bytes seen and the last limit bytes of output.
func (e *ends) Snapshot(limit int) (int, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.total == 0 {
		return 0, ""
	}
	var raw []byte
	if len(e.tail) >= limit {
		raw = e.tail[len(e.tail)-limit:]
	} else {
		need := limit - len(e.tail)
		h := e.head[max(0, len(e.head)-need):]
		raw = append(append([]byte(nil), h...), e.tail...)
	}
	text := string(raw)
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "")
	}
	return e.total, text
}

func (e *ends) String() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	tail := e.tail[max(0, len(e.tail)-keep):]
	text := string(e.head)
	if cut := e.total - len(e.head) - len(tail); cut > 0 {
		text += fmt.Sprintf("\n… %d bytes left out …\n", cut)
	}
	text += string(tail)
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "�")
	}
	return text
}
