package workers

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/config"
)

// These pin the exact argv contract for each CLI so flag changes are deliberate.
func TestBuildArgs(t *testing.T) {
	cases := []struct {
		worker string
		cfg    config.WorkerConfig
		bin    string
		want   []string
	}{
		{"claude", config.WorkerConfig{Mode: config.WorkerModeReadOnly}, "claude",
			[]string{"-p", "do it", "--output-format", "stream-json", "--verbose", "--no-session-persistence", "--permission-mode", "dontAsk", "--allowedTools", "Read,Glob,Grep,WebSearch,WebFetch"}},
		{"claude", config.WorkerConfig{Mode: config.WorkerModeAcceptEdits, Model: "opus"}, "claude",
			[]string{"-p", "do it", "--output-format", "stream-json", "--verbose", "--no-session-persistence", "--permission-mode", "acceptEdits", "--model", "opus"}},
		{"codex", config.WorkerConfig{Mode: config.WorkerModeReadOnly}, "codex",
			[]string{"exec", "do it", "--json", "--sandbox", "read-only"}},
		{"codex", config.WorkerConfig{Mode: config.WorkerModeAcceptEdits}, "codex",
			[]string{"exec", "do it", "--json", "--sandbox", "workspace-write"}},
		{"agy", config.WorkerConfig{Mode: config.WorkerModePlan}, "agy",
			[]string{"-p", "do it", "--output-format", "stream-json", "--sandbox", "--disable-slash-commands", "--mode", "plan"}},
	}
	for _, c := range cases {
		bin, args, err := BuildArgs(c.worker, "do it", c.cfg)
		if err != nil || bin != c.bin || !slices.Equal(args, c.want) {
			t.Errorf("BuildArgs(%s, %s):\n got %s %q (%v)\nwant %s %q", c.worker, c.cfg.Mode, bin, args, err, c.bin, c.want)
		}
	}
	if _, _, err := BuildArgs("rm", "x", config.WorkerConfig{}); err == nil {
		t.Errorf("unknown worker should error")
	}
}

func TestSafePromptPreventsFlagInjection(t *testing.T) {
	for _, p := range []string{"--dangerously-bypass-approvals-and-sandbox", "  -p evil", "\n--yolo"} {
		_, args, _ := BuildArgs("codex", p, config.WorkerConfig{Mode: config.WorkerModeReadOnly})
		if args[1][0] == '-' {
			t.Errorf("prompt %q reached argv as a flag: %q", p, args[1])
		}
	}
	if got := SafePrompt("summarize the repo"); got != "summarize the repo" {
		t.Errorf("normal prompts must be unchanged, got %q", got)
	}
}

func TestExtractStreamSnippet(t *testing.T) {
	cases := map[string]string{
		`{"type":"system","subtype":"init","model":"claude-x"}`:                            "Initialized (claude-x)",
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Grep"}]}}`:   "Using tool: Grep",
		`{"type":"result","result":"All good"}`:                                            "Done: All good",
		`{"type":"rate_limit_event"}`:                                                      "",
		`{"type":"item.completed","item":{"type":"command_execution","command":"ls -la"}}`: "Running: ls -la",
		`plain text line`: "plain text line",
	}
	for in, want := range cases {
		if got := extractStreamSnippet(in); got != want {
			t.Errorf("extractStreamSnippet(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestJobTimeout(t *testing.T) {
	cases := map[int]time.Duration{0: DefaultTimeout, -5: DefaultTimeout, 45: 45 * time.Minute, 100000: MaxTimeout}
	for mins, want := range cases {
		if got := JobTimeout(config.WorkerConfig{TimeoutMinutes: mins}); got != want {
			t.Errorf("JobTimeout(%d) = %v, want %v", mins, got, want)
		}
	}
	if DefaultTimeout < 30*time.Minute {
		t.Errorf("default timeout %v is too short for real research jobs", DefaultTimeout)
	}
}

func TestJobStopsAtTimeLimit(t *testing.T) {
	m := NewManager(nil)
	m.timeoutOverride = 50 * time.Millisecond
	m.SetRunner(
		func(ctx context.Context, _ string, _ []string, _ string, _ func(string)) (string, error) {
			<-ctx.Done()
			return "partial findings", ctx.Err()
		},
		func(bin string) (string, error) { return "/bin/" + bin, nil },
	)
	done := make(chan Job, 1)
	if _, err := m.StartBackground("claude", "look into it", t.TempDir(), config.WorkerConfig{}, func(j Job, _ error) { done <- j }); err != nil {
		t.Fatal(err)
	}
	select {
	case j := <-done:
		if j.Status != JobFailed || !strings.Contains(j.Error, "time limit") || j.Summary != "partial findings" {
			t.Fatalf("unexpected job after timeout: %+v", j)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("job did not stop at its time limit")
	}
}
