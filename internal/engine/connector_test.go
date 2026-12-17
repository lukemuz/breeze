package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/goals"
)

// An isolated stdio fixture. Wait for the request before writing any result.
func TestConnectorHelper(t *testing.T) {
	file := os.Getenv("BREEZE_TEST_MCP_CALL")
	if file == "" {
		return
	}
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for _, method := range []string{"initialize", "notifications/initialized", "tools/call"} {
		var message struct {
			Method string
			ID     int
			Params struct {
				Name      string
				Arguments map[string]string
			}
		}
		if in.Decode(&message) != nil || message.Method != method {
			os.Exit(2)
		}
		if method == "initialize" {
			_ = out.Encode(map[string]any{"id": message.ID, "jsonrpc": "2.0", "result": map[string]any{}})
		}
		if method == "tools/call" {
			if message.Params.Name != "draft" || message.Params.Arguments["subject"] != "test" {
				os.Exit(3)
			}
			if os.WriteFile(file, []byte("called"), 0600) != nil {
				os.Exit(4)
			}
			_ = out.Encode(map[string]any{"id": message.ID, "jsonrpc": "2.0", "result": map[string]any{"content": []any{map[string]any{"type": "text", "text": "draft saved"}}}})
		}
	}
}

func TestConnectorWaitsForApproval(t *testing.T) {
	for _, changed := range []bool{false, true} {
		e := newTestEngine(t)
		called := filepath.Join(t.TempDir(), "calls")
		t.Setenv("BREEZE_TEST_MCP_CALL", called)
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		configure := func(tool string) {
			raw, _ := json.Marshal([]connectors.Connector{{Info: connectors.Info{ID: "mail", Tool: tool, Description: "Prepare a draft"}, Command: exe, Args: []string{"-test.run=^TestConnectorHelper$"}}})
			if err := os.WriteFile(filepath.Join(e.DataDir, "connectors.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		configure("draft")
		e.SetCustomProvider(reportProvider{goals.Report{Outcome: goals.OutcomeProgress, Summary: "Draft?", Action: "connector", Input: `{"subject":"test"}`}})
		g := runGoal(t, e, goals.Goal{Objective: "Prepare a draft", Connector: "mail"})
		if g.Status != goals.StatusWaiting {
			t.Fatalf("expected proposal %+v", g.LastRun)
		}
		if _, err := os.Stat(called); !os.IsNotExist(err) {
			t.Fatal("executed before approval")
		}
		if changed {
			configure("other")
		}
		err = e.ResolveAction(g.ID, g.Action.ID, true, "")
		if changed {
			if err == nil {
				t.Fatal("dispatched to changed tool")
			}
			if _, err := os.Stat(called); !os.IsNotExist(err) {
				t.Fatal("unexpected dispatch")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		waitForGoalFollowup(t, e, g)
		g, _ = e.Goals.Get(g.ID)
		if g.Action.State != "done" || g.Action.Result != "draft saved" {
			t.Fatalf("result %+v", g.Action)
		}
		if _, err := os.Stat(called); err != nil {
			t.Fatal(err)
		}
	}
}

func waitForGoalFollowup(t *testing.T, e *Engine, g goals.Goal) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		after, _ := e.Goals.Get(g.ID)
		if after.Status == goals.StatusPaused {
			t.Fatalf("action failed: %+v", after.Action)
		}
		if after.LastRun.ID != g.LastRun.ID {
			e.Runner.Wait()
			return
		}
		time.Sleep(time.Millisecond * 5)
	}
	t.Fatal("no follow-up run")
}

func TestWorkerActionAndPermissions(t *testing.T) {
	for _, change := range []bool{false, true} {
		e := newTestEngine(t)
		_, err := e.Settings.Update(func(s *config.Settings) { w := s.Workers["codex"]; w.Enabled = true; s.Workers["codex"] = w })
		if err != nil {
			t.Fatal(err)
		}
		ran := make(chan struct{}, 1)
		e.Workers.SetRunner(func(_ context.Context, bin string, args []string, dir string, _ func(string)) (string, error) {
			ran <- struct{}{}
			return "worker result", nil
		}, func(bin string) (string, error) { return bin, nil })
		e.SetCustomProvider(reportProvider{goals.Report{Outcome: goals.OutcomeProgress, Summary: "Review?", Action: "worker", Input: "Review changes"}})
		g := runGoal(t, e, goals.Goal{Objective: "Check repo", Worker: "codex"})
		if g.Status != goals.StatusWaiting || len(ran) > 0 {
			t.Fatalf("no proposal %+v", g.LastRun)
		}
		if change {
			_, err = e.Settings.Update(func(s *config.Settings) { s.WorkspaceRoot = t.TempDir() })
			if err != nil {
				t.Fatal(err)
			}
		}
		err = e.ResolveAction(g.ID, g.Action.ID, true, "")
		if change {
			if err == nil || len(ran) > 0 {
				t.Fatal("stale worker grant accepted")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		waitForGoalFollowup(t, e, g)
		g, _ = e.Goals.Get(g.ID)
		if len(ran) != 1 || g.Action.JobID == "" || !strings.Contains(g.Action.Result, "worker result") {
			t.Fatalf("missing worker receipt %+v", g.Action)
		}
	}
}
