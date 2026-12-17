package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/inbox"
	"github.com/lukemuz/breeze/internal/notify"
	"github.com/lukemuz/luft"
	"github.com/lukemuz/luft/tools/clock"
)

// ErrNoReport is returned when the model ends a goal run without goal_report.
var ErrNoReport = errors.New("the model ended the run without calling goal_report")

// goalRecorder collects tool calls for the run record. Goal runs never emit
// chat tool events, so the chat UI is unaffected by background work.
type goalRecorder struct {
	mu    sync.Mutex
	calls []string
}

func (r *goalRecorder) Record(_ context.Context, ev luft.Event) {
	if ev.Type == luft.EventToolCallStart && ev.ToolName != "goal_report" {
		r.mu.Lock()
		r.calls = append(r.calls, ev.ToolName)
		r.mu.Unlock()
	}
}

func (r *goalRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// executeGoal is the goals.Executor: one model-driven run of a goal.
func (e *Engine) executeGoal(ctx context.Context, in goals.RunInput) (goals.RunOutput, error) {
	rec := &goalRecorder{}
	client, model, err := e.buildClient(rec, 4096)
	if err != nil {
		return goals.RunOutput{}, err
	}
	out := goals.RunOutput{Model: model}

	var mu sync.Mutex
	var report *goals.Report
	reportTool, reportFn := luft.NewTypedTool(
		"goal_report",
		"File the result of this run. Call exactly once, at the end.",
		luft.Object(
			luft.String("outcome", "Result of this run", luft.Required(), luft.Enum("progress", "nothing_new", "needs_user", "done", "blocked")),
			luft.String("summary", "1-3 sentences for the user (required unless nothing_new)"),
			luft.String("notes_append", "Facts to remember for next run: what you checked, values seen, links"),
			luft.String("question", "One specific question for the user (required for needs_user)"),
			luft.String("next_check", "When to check again, e.g. 30m, 6h, tomorrow 09:00"),
		),
		func(_ context.Context, r goals.Report) (string, error) {
			if err := r.Validate(); err != nil {
				return "", err
			}
			mu.Lock()
			report = &r
			mu.Unlock()
			return "Report recorded.", nil
		},
	)

	// Terminal: a successful report ends the loop immediately.
	bindings := []luft.ToolBinding{{Tool: reportTool, Func: reportFn, Meta: luft.ToolMetadata{Source: "goals", Terminal: true}}}
	if in.Goal.HasTool(goals.ToolMemory) {
		bindings = append(bindings, e.memoryReadBinding())
	}
	toolsets := []luft.Toolset{clock.New().Toolset(), luft.Tools(bindings...)}
	if in.Goal.HasTool(goals.ToolWeb) {
		toolsets = append(toolsets, e.webToolset())
	}
	ts := luft.MustJoin(toolsets...).Wrap(luft.WithPanicRecovery(), luft.WithResultLimit(12_000))

	agent := luft.Agent{
		Client:  client,
		System:  e.goalSystemPrompt(in.Goal),
		Tools:   ts,
		MaxIter: in.Goal.Budget.MaxIter,
		Context: luft.ContextManager{MaxTokens: 24000, KeepRecent: 12},
	}
	got := func() *goals.Report {
		mu.Lock()
		defer mu.Unlock()
		return report
	}

	history := []luft.Message{luft.NewUserMessage(goalUserMessage(in, time.Local))}
	result, err := agent.Step(ctx, history)
	out.InputTokens += result.Usage.InputTokens
	out.OutputTokens += result.Usage.OutputTokens
	if err != nil && got() == nil && !errors.Is(err, luft.ErrMaxIter) {
		out.ToolCalls = rec.snapshot()
		return out, err
	}

	// One nudge for models that forget the protocol.
	if got() == nil && ctx.Err() == nil {
		nudge := append(append([]luft.Message(nil), result.Messages...),
			luft.NewUserMessage("You have not filed a report yet. Call goal_report now with what you found (use nothing_new if there is nothing worth telling the user)."))
		agent.MaxIter = 2
		result2, err2 := agent.Step(ctx, nudge)
		out.InputTokens += result2.Usage.InputTokens
		out.OutputTokens += result2.Usage.OutputTokens
		if got() == nil {
			out.ToolCalls = rec.snapshot()
			if err2 != nil && !errors.Is(err2, luft.ErrMaxIter) {
				return out, err2
			}
			return out, ErrNoReport
		}
	}
	out.ToolCalls = rec.snapshot()
	out.Report = *got()
	return out, nil
}

// onGoalEvent turns runner events into UI events, inbox cards and pushes.
func (e *Engine) onGoalEvent(ev goals.Event) {
	detail := "started"
	if ev.Kind == goals.EventRunFinished {
		detail = "finished"
	}
	e.publish(WireEvent{Type: "goal_run", GoalID: ev.Goal.ID, Text: ev.Goal.Title, Detail: detail})
	if ev.Kind != goals.EventRunFinished {
		return
	}
	defer e.publish(WireEvent{Type: "state_changed", GoalID: ev.Goal.ID})
	if !ev.Surface {
		return
	}

	var title, body string
	tags := []string{}
	switch {
	case ev.Goal.Status == goals.StatusFailed:
		title, body = ev.Goal.Title+" stopped", ev.Run.Summary
		tags = append(tags, "warning")
	case ev.Run.Outcome == goals.OutcomeNeedsUser:
		title, body = ev.Goal.Title+" needs you", ev.Run.Question
		if ev.Run.Summary != "" {
			body = ev.Run.Summary + "\n\n**Question:** " + ev.Run.Question
		}
		tags = append(tags, "question")
	case ev.Run.Outcome == goals.OutcomeDone:
		title, body = ev.Goal.Title+" is done", ev.Run.Summary
		tags = append(tags, "white_check_mark")
	case ev.Run.Outcome == goals.OutcomeBlocked:
		title, body = ev.Goal.Title+" is blocked", ev.Run.Summary
		tags = append(tags, "construction")
	default:
		title, body = ev.Goal.Title, ev.Run.Summary
	}
	_, _ = e.Inbox.Add(inbox.Item{
		Kind:    "goal",
		GoalID:  ev.Goal.ID,
		Outcome: string(ev.Run.Outcome),
		Title:   title,
		Body:    body,
	})

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := e.Notify.Send(ctx, notify.Message{Title: title, Body: body, Urgent: ev.Urgent, Tags: tags}); err != nil {
			log.Printf("breezed: notify: %v", err)
		}
	}()
}

// DeleteGoal removes a goal and hides its inbox cards.
func (e *Engine) DeleteGoal(id string) error {
	if e.Runner.IsRunning(id) {
		return fmt.Errorf("%w: wait for the current run to finish", goals.ErrAlreadyRunning)
	}
	if err := e.Goals.Delete(id); err != nil {
		return err
	}
	e.Inbox.DismissGoal(id)
	e.publish(WireEvent{Type: "state_changed", GoalID: id})
	return nil
}
