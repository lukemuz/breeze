package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/goals"
)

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
