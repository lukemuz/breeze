package shell

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func run(t *testing.T, c Command) Result {
	t.Helper()
	r, err := Run(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRun(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BREEZE_TOKEN", "private")
	if r := run(t, Command{Dir: dir, Text: "echo out; echo err >&2; echo $BREEZE_TOKEN; exit 3"}); r.Exit != 3 || r.Output != "out\nerr\n\n" {
		t.Fatalf("%+v", r)
	}
	start := time.Now()
	r := run(t, Command{Dir: dir, Text: "echo begun; sleep 30 & sleep 30", Timeout: 200 * time.Millisecond})
	if !r.TimedOut || !strings.Contains(r.String(), "begun") || time.Since(start) > 4*time.Second {
		t.Fatalf("%+v after %s", r, time.Since(start))
	}
	r = run(t, Command{Dir: dir, Text: "echo first; head -c 100000 /dev/zero | tr '\\0' x; echo; echo last"})
	if len(r.Output) > 3*keep || !strings.HasPrefix(r.Output, "first") || !strings.HasSuffix(r.Output, "last\n") || !strings.Contains(r.Output, "left out") {
		t.Fatal(len(r.Output))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Run(ctx, Command{Dir: dir, Text: "true"}); err == nil {
		t.Fatal("ran after being stopped")
	}
}

func TestSandbox(t *testing.T) {
	if !Sandboxed() {
		t.Skip("bubblewrap is not available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DEPLOY_TOKEN", "private")
	project, other, data := filepath.Join(home, "Projects", "demo"), filepath.Join(home, "Documents"), t.TempDir()
	for path, text := range map[string]string{
		filepath.Join(project, "main.txt"):     "hello",
		filepath.Join(project, ".git/config"):  "[core]",
		filepath.Join(other, "diary.txt"):      "secret",
		filepath.Join(home, ".ssh/id_ed25519"): "secret",
		filepath.Join(home, ".gitconfig"):      "[user]",
		filepath.Join(data, "token"):           "secret",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := Command{Dir: project, Sandbox: true, Cache: filepath.Join(data, "cache"), Hide: []string{data}}
	works := func(text string) {
		t.Helper()
		c.Text = text
		if r := run(t, c); r.Exit != 0 {
			t.Errorf("%q should work: %s", text, r)
		}
	}
	blocked := func(text string) {
		t.Helper()
		c.Text = text
		if r := run(t, c); r.Exit == 0 || strings.Contains(r.Output, "secret") || strings.Contains(r.Output, "private") {
			t.Errorf("%q should be blocked: %s", text, r)
		}
	}
	works("cat main.txt && echo changed > main.txt && mkdir -p build")
	works("cat ~/.gitconfig .git/config")
	works("mkdir -p ~/.cache/tool && echo kept > ~/.cache/tool/x")
	works("grep -q kept ~/.cache/tool/x")
	blocked("cat ../../Documents/diary.txt")
	blocked("cat ~/.ssh/id_ed25519")
	blocked("cat " + filepath.Join(data, "token"))
	blocked("mkdir -p .git/hooks && echo x > .git/hooks/pre-commit")
	blocked("touch /etc/breeze-test /usr/breeze-test")
	blocked("printenv DEPLOY_TOKEN")
	blocked("ls /run/user/*/bus")
	if _, err := exec.LookPath("curl"); err == nil {
		blocked("curl -sm 3 http://1.1.1.1")
	}
	if got, _ := os.ReadFile(filepath.Join(project, "main.txt")); string(got) != "changed\n" {
		t.Fatalf("the project did not change: %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".cache")); err == nil {
		t.Fatal("wrote to the real cache")
	}
}

func TestLiveOutputStreaming(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	var chunks []string
	r := run(t, Command{
		Dir:  dir,
		Text: "echo step-one; sleep 0.5; echo step-two",
		OnOutput: func(tail string) {
			mu.Lock()
			chunks = append(chunks, tail)
			mu.Unlock()
		},
	})
	if r.Exit != 0 || !strings.Contains(r.Output, "step-two") {
		t.Fatalf("unexpected result: %+v", r)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(chunks) == 0 || !strings.Contains(chunks[0], "step-one") {
		t.Fatalf("expected live output chunk containing step-one, got %q", chunks)
	}
}
