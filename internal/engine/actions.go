package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/inbox"
	"github.com/lukemuz/breeze/internal/workers"
)

// ResolveAction claims the exact persisted proposal before starting work.
// Neither repeated requests nor a daemon restart can execute it twice.
func (e *Engine) ResolveAction(id, actionID string, approve bool, reason string) error {
	g, err := e.Goals.Update(id, func(g *goals.Goal) error {
		if !pending(*g, actionID) {
			return errors.New("this proposal is no longer pending")
		}
		g.Status = goals.StatusWorking
		g.Action.State = "running"
		return nil
	})
	if err != nil {
		return err
	}
	e.GoalChanged(id)
	a := g.Action
	finish := func(status, result, jobID string) error { return e.finishAction(id, actionID, status, result, jobID) }
	if !approve {
		return finish("denied", strings.TrimSpace(reason), "")
	}
	fail := func(err error) error {
		if persistErr := finish("failed", err.Error(), ""); persistErr != nil {
			return persistErr
		}
		return err
	}
	cfg, n, err := e.goalContext(g)
	if err != nil {
		return fail(err)
	}
	if a.Revision != n.Revision {
		return fail(errors.New("linked note has changed. Request a new proposal"))
	}
	if a.Kind == "append_note" || a.Kind == "add_task" {
		if n.ID == "" {
			return fail(errors.New("missing linked note"))
		}
		if a.Kind == "add_task" {
			n.Body = strings.TrimRight(n.Body, "\n") + "\n\n- [ ] " + a.Input + "\n"
		} else {
			n.Body = strings.TrimRight(n.Body, "\n") + "\n\n> **Breeze · " + time.Now().Format("2006-01-02") + "**\n> " + strings.ReplaceAll(a.Input, "\n", "\n> ") + "\n"
		}
		if _, err := e.Notebook.Save(n); err != nil {
			return fail(err)
		}
		e.NotesChanged()
		return finish("done", "Approved update saved to the linked note", "")
	}
	if a.Kind == "update_app" {
		if g.App == "" || g.App != a.Target {
			return fail(errors.New("no authorized app"))
		}
		if err := e.Artifacts.ApplyData(a.Target, a.AppRevision, []byte(a.Input)); err != nil {
			return fail(err)
		}
		e.publish(WireEvent{Type: "artifact_updated", Detail: a.Target})
		return finish("done", "Updated "+a.Target, "")
	}
	if a.Kind == "connector" || a.Kind == "mcp" {
		var call func(context.Context, string) (string, error)
		if a.Kind == "mcp" {
			t, err := e.approvedTool(g)
			if err != nil {
				return fail(err)
			}
			call = func(ctx context.Context, args string) (string, error) { return t.Call(ctx, e.DataDir, args) }
		} else {
			c, err := connectors.Get(e.DataDir, g.Connector)
			if err != nil || c.Revision() != a.ConnectorRevision || a.Target != c.ID || a.Tool != c.Tool {
				return fail(errors.New("connector changed. Request a new proposal"))
			}
			call = c.Call
		}
		go func() {
			result, err := call(context.Background(), a.Input)
			status := "done"
			if err != nil {
				status = "failed"
				result = err.Error() + ". Check for external effects before retrying."
			}
			if err = finish(status, result, ""); err != nil {
				_, _ = e.Inbox.Add(inbox.Item{Kind: "notice", Title: "Could not save connector outcome", Body: err.Error()})
			}
		}()
		return nil
	}
	w, ok := cfg.Workers[a.Kind]
	dir, err := ResolveWorkDir(cfg.WorkspaceRoot, "")
	if !ok || g.Worker != a.Kind || !w.Enabled || string(w.Mode) != a.Mode || err != nil || dir != a.Folder {
		return fail(errors.New("worker permissions or folder changed. Request a new proposal"))
	}
	_, err = e.Workers.StartBackground(a.Kind, a.Input, dir, w, func(job workers.Job, _ error) {
		result := strings.TrimSpace(job.Error + "\n" + job.Summary)
		if err := finish(string(job.Status), result, job.ID); err != nil {
			_, _ = e.Inbox.Add(inbox.Item{Kind: "notice", Title: "Could not save job outcome", Body: err.Error()})
		}
	})
	if err != nil {
		return fail(err)
	}
	return nil
}

func (e *Engine) finishAction(id, actionID, status, result, jobID string) error {
	g, err := e.Goals.Update(id, func(g *goals.Goal) error {
		if g.Action == nil || g.Action.ID != actionID || g.Status != goals.StatusWorking {
			return errors.New("no matching action in progress")
		}
		a := g.Action
		a.State = status
		a.Verification = "uncertain"
		switch status {
		case "done":
			if a.Kind == "append_note" || a.Kind == "add_task" || a.Kind == "update_app" || (a.Kind == "mcp" && a.Target == "@gmail" && a.Tool == "create_draft") {
				a.Verification = "confirmed"
			}
		case "failed":
			if a.Kind != "connector" && a.Kind != "mcp" && jobID == "" {
				a.Verification = "failed"
			}
		case "denied":
			a.Verification = "declined"
		}
		a.Result = result
		a.JobID = jobID
		a.At = time.Now().UTC()
		g.NextRunAt = a.At
		g.Status = goals.StatusActive
		if status == "failed" || status == "canceled" || status == "interrupted" {
			g.Status = goals.StatusPaused
		}
		return nil
	})
	if err != nil {
		return err
	}
	a := g.Action
	title := fmt.Sprintf("%s · %s %s", g.Title, a.Kind, status)
	if a.Verification == "uncertain" {
		title += " · outcome unverified"
	}
	rec := goals.RunRecord{ID: actionID + "-result", GoalID: id, Trigger: "action", Outcome: goals.OutcomeProgress, StartedAt: a.At, FinishedAt: a.At, Summary: title, Action: a, Surfaced: true}
	if g.Status == goals.StatusPaused {
		rec.Outcome = goals.OutcomeBlocked
		rec.Summary += ". Goal paused for review."
	}
	err = e.Goals.AppendRun(rec)
	_, inboxErr := e.Inbox.Add(inbox.Item{Kind: "goal", GoalID: id, RunID: rec.ID, Title: rec.Summary, Body: result, Outcome: string(rec.Outcome)})
	e.GoalChanged(id)
	// NextRunAt is already due. The scheduler also recovers a missed wake or
	// a full budget, including a crash between persisting and starting the run.
	if g.Status == goals.StatusActive {
		_ = e.Runner.RunNow(id, "action")
	}
	return errors.Join(err, inboxErr)
}

func (e *Engine) GoalChanged(id string) { e.publish(WireEvent{Type: "state_changed", GoalID: id}) }

// ReviseAction replaces a pending draft. The old token cannot authorize the new text.
func (e *Engine) ReviseAction(id, actionID, input string) error {
	if len(input) > 24000 || strings.TrimSpace(input) == "" {
		return errors.New("provide a draft up to 24 KB")
	}
	g, err := e.Goals.Get(id)
	if err != nil {
		return err
	}
	a := g.Action
	if !pending(g, actionID) {
		return errors.New("this proposal is no longer pending")
	}
	cfg, n, err := e.goalContext(g)
	if err != nil {
		return err
	}
	if n.Revision != a.Revision {
		return errors.New("linked note changed. Request a new proposal")
	}
	switch a.Kind {
	case "add_task", "append_note":
		if n.ID == "" {
			return errors.New("missing note")
		}
		if a.Kind == "add_task" && (strings.ContainsAny(input, "\n\r") || len(input) > 1000) {
			return errors.New("use one short task line")
		}
	case "update_app", "connector", "mcp":
		input, err = connectors.Arguments(input)
		if err != nil {
			return err
		}
		if a.Kind == "update_app" {
			_, rev, err := e.Artifacts.Snapshot(g.App)
			if err != nil || g.App != a.Target || rev != a.AppRevision {
				return errors.New("app data changed")
			}
			if len(input) > 12000 {
				return errors.New("app data exceeds 12 KB")
			}
		} else if a.Kind == "mcp" {
			if _, err := e.approvedTool(g); err != nil {
				return err
			}
		} else {
			c, err := connectors.Get(e.DataDir, g.Connector)
			if err != nil || a.Target != c.ID || a.Tool != c.Tool || c.Revision() != a.ConnectorRevision {
				return errors.New("connector changed")
			}
		}
	default:
		dir, err := ResolveWorkDir(cfg.WorkspaceRoot, "")
		if err != nil || g.Worker != a.Kind || a.Folder != dir || string(cfg.Workers[a.Kind].Mode) != a.Mode {
			return errors.New("worker or folder changed")
		}
	}
	if input == a.Input {
		return errors.New("the proposal is unchanged")
	}
	var key [16]byte
	if _, err = rand.Read(key[:]); err != nil {
		return err
	}
	now := time.Now().UTC()
	updated, err := e.Goals.Update(id, func(cur *goals.Goal) error {
		if !pending(*cur, actionID) {
			return errors.New("the original proposal is no longer pending")
		}
		edited := cur.Action
		if edited.Original == "" {
			edited.Original = edited.Input
		}
		edited.Previous = edited.Input
		edited.Input = input
		edited.At = now
		edited.ID = hex.EncodeToString(key[:])
		return nil
	})
	if err != nil {
		return err
	}
	defer e.GoalChanged(id)
	return e.Goals.AppendRun(goals.RunRecord{ID: updated.Action.ID, GoalID: id, Action: updated.Action, Trigger: "edit", StartedAt: now, FinishedAt: now, Outcome: goals.OutcomeApproval, Summary: "Edited by you. Awaiting a new approval."})
}

func pending(g goals.Goal, id string) bool {
	return g.Status == goals.StatusWaiting && g.Action != nil && g.Action.ID == id && g.Action.State == "pending"
}
