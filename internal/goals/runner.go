package goals

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors returned by RunNow.
var (
	ErrAlreadyRunning = errors.New("goal is already running")
	ErrGoalDone       = errors.New("goal is done; reopen it before running")
)

// EventKind distinguishes runner events.
type EventKind string

const (
	EventRunStarted  EventKind = "run_started"
	EventRunFinished EventKind = "run_finished"
)

// Event is emitted when runs start and finish.
type Event struct {
	Kind EventKind
	Goal Goal
	Run  RunRecord
	// Surface is true when the run produced something new for the user.
	Surface bool
	// Urgent marks outcomes that need the user (needs_user, failed).
	Urgent bool
}

// Runner schedules and executes goal runs.
type Runner struct {
	store   *Store
	exec    Executor
	onEvent func(Event)

	// Tunables; set before Start.
	Tick          time.Duration
	MaxConcurrent int
	RunTimeout    time.Duration
	Loc           *time.Location
	Now           func() time.Time

	mu      sync.Mutex
	running map[string]bool
	sem     chan struct{}
	wg      sync.WaitGroup
	baseCtx context.Context
}

// NewRunner creates a runner. onEvent may be nil.
func NewRunner(store *Store, exec Executor, onEvent func(Event)) *Runner {
	return &Runner{
		store:         store,
		exec:          exec,
		onEvent:       onEvent,
		Tick:          30 * time.Second,
		MaxConcurrent: 2,
		RunTimeout:    5 * time.Minute,
		Loc:           time.Local,
		Now:           func() time.Time { return time.Now().UTC() },
		running:       map[string]bool{},
	}
}

func (r *Runner) init(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sem == nil {
		r.sem = make(chan struct{}, max(1, r.MaxConcurrent))
	}
	if ctx != nil && r.baseCtx == nil {
		r.baseCtx = ctx
	}
}

// Start runs the scheduling loop until ctx is canceled.
func (r *Runner) Start(ctx context.Context) {
	r.init(ctx)
	go func() {
		r.DispatchDue(ctx)
		t := time.NewTicker(r.Tick)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				r.DispatchDue(ctx)
			}
		}
	}()
}

// DispatchDue launches every active goal whose NextRunAt has passed and
// returns how many runs were started.
func (r *Runner) DispatchDue(ctx context.Context) int {
	r.init(ctx)
	now := r.Now()
	day := now.In(r.loc()).Format("2006-01-02")
	launched := 0
	for _, g := range r.store.List() {
		if g.Status != StatusActive || g.NextRunAt.After(now) || r.IsRunning(g.ID) {
			continue
		}
		if g.atLimit(day) {
			next := nextLocalMidnight(now, r.loc()).Add(5 * time.Minute)
			_, _ = r.store.Update(g.ID, func(cur *Goal) error {
				if cur.Status != StatusActive || cur.NextRunAt.After(now) || !cur.atLimit(day) {
					return errors.New("schedule changed")
				}
				if cur.DeferredFrom == nil {
					cur.DeferredFrom = copyTime(&cur.NextRunAt)
				}
				cur.NextRunAt = next
				return nil
			})
			continue
		}
		if r.launch(ctx, g.ID, "schedule") {
			launched++
		}
	}
	return launched
}

func (g Goal) atLimit(day string) bool {
	return g.RunsDay == day && (g.RunsToday >= g.Budget.MaxRunsPerDay || (g.Budget.MaxTokensPerDay > 0 && g.TokensToday >= g.Budget.MaxTokensPerDay))
}

func (g Goal) Locked() bool { return g.Status == StatusWaiting || g.Status == StatusWorking }

// RunNow starts a run immediately. Failed and needs_user goals are resumed
// first; paused goals run once and stay paused.
func (r *Runner) RunNow(id, trigger string) error {
	g, err := r.store.Get(id)
	if err != nil {
		return err
	}
	if g.Locked() {
		return errors.New("resolve or finish the current action first")
	}
	if g.atLimit(r.Now().In(r.loc()).Format("2006-01-02")) {
		return errors.New("daily goal budget reached")
	}
	if g.Status == StatusDone {
		return ErrGoalDone
	}
	if r.IsRunning(id) {
		return ErrAlreadyRunning
	}
	if g.Status == StatusFailed || g.Status == StatusNeedsUser {
		if _, err := r.store.Update(id, func(cur *Goal) error {
			cur.Status = StatusActive
			cur.Question = ""
			cur.ConsecutiveErrors = 0
			return nil
		}); err != nil {
			return err
		}
	}
	if trigger == "" {
		trigger = "manual"
	}
	r.init(nil)
	if !r.launch(r.ctx(), id, trigger) {
		return ErrAlreadyRunning
	}
	return nil
}

// Answer records the user's answer to an open question in the goal's notes,
// resumes the goal and runs it.
func (r *Runner) Answer(id, answer string) error {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return errors.New("answer is required")
	}
	g, err := r.store.Get(id)
	if err != nil {
		return err
	}
	if g.Status != StatusNeedsUser || r.IsRunning(id) {
		return errors.New("this goal has no open question")
	}
	now := r.Now().In(r.loc())
	text := answer
	if q := strings.TrimSpace(g.Question); q != "" {
		text = "Question: " + q + "\nAnswer: " + answer
	}
	if err := r.store.AppendNotes(id, now.Format("2006-01-02 15:04")+" (user)", text); err != nil {
		return err
	}
	if _, err := r.store.Update(id, func(cur *Goal) error {
		cur.Status = StatusActive
		cur.Question = ""
		cur.ConsecutiveErrors = 0
		cur.NextRunAt = r.Now()
		return nil
	}); err != nil {
		return err
	}
	if g.atLimit(now.Format("2006-01-02")) {
		return nil
	}
	return r.RunNow(id, "answer")
}

// IsRunning reports whether a run is in flight (or queued) for id.
func (r *Runner) IsRunning(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running[id]
}

// RunningIDs returns the set of goals with a run in flight.
func (r *Runner) RunningIDs() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]bool, len(r.running))
	for k, v := range r.running {
		out[k] = v
	}
	return out
}

// Wait blocks until all in-flight runs finish (used by tests and shutdown).
func (r *Runner) Wait() { r.wg.Wait() }

func (r *Runner) ctx() context.Context {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.baseCtx != nil {
		return r.baseCtx
	}
	return context.Background()
}

func (r *Runner) loc() *time.Location {
	if r.Loc == nil {
		return time.Local
	}
	return r.Loc
}

func (r *Runner) launch(ctx context.Context, id, trigger string) bool {
	r.mu.Lock()
	if r.running[id] {
		r.mu.Unlock()
		return false
	}
	r.running[id] = true
	r.wg.Add(1)
	r.mu.Unlock()
	go r.run(ctx, id, trigger)
	return true
}

func (r *Runner) emit(ev Event) {
	if r.onEvent != nil {
		r.onEvent(ev)
	}
}

func (r *Runner) run(ctx context.Context, id, trigger string) {
	defer r.wg.Done()
	release := sync.OnceFunc(func() {
		r.mu.Lock()
		delete(r.running, id)
		r.mu.Unlock()
	})
	defer release()

	select {
	case r.sem <- struct{}{}:
		defer func() { <-r.sem }()
	case <-ctx.Done():
		return
	}

	g, err := r.store.Get(id)
	if err != nil {
		return
	}
	if g.atLimit(r.Now().In(r.loc()).Format("2006-01-02")) || g.Locked() || g.Status == StatusDone || (trigger == "schedule" && g.Status != StatusActive) {
		return
	}
	notes, notesErr := r.store.Notes(id)
	recent, _ := r.store.Runs(id, RecentRuns)
	loc := r.loc()

	rec := RunRecord{ID: newRunID(), GoalID: id, Trigger: trigger, StartedAt: r.Now()}
	// Allow two scheduler ticks of ordinary dispatch jitter. Never infer
	// whether a delay came from sleep or a stopped service.
	if g.Status == StatusActive && !g.NextRunAt.After(rec.StartedAt) || g.DeferredFrom != nil {
		rec.ScheduledFor = copyTime(&g.NextRunAt)
		rec.PreviousVerified = copyTime(g.LastVerified)
		if g.DeferredFrom != nil {
			rec.ScheduledFor = copyTime(g.DeferredFrom)
			rec.DelayReason = "budget"
		} else if rec.StartedAt.Sub(g.NextRunAt) > 2*r.Tick {
			rec.DelayReason = "late"
		}
	}
	r.emit(Event{Kind: EventRunStarted, Goal: g, Run: rec})

	runCtx, cancel := context.WithTimeout(ctx, r.RunTimeout)
	var out RunOutput
	execErr := notesErr
	if execErr == nil {
		out, execErr = r.exec(runCtx, RunInput{Goal: g, Notes: notes, Recent: recent, Trigger: trigger, Now: rec.StartedAt})
	}
	cancel()
	if ctx.Err() != nil {
		return
	}
	if execErr == nil {
		if verr := out.Report.Validate(); verr != nil {
			execErr = fmt.Errorf("invalid report: %w", verr)
		}
	}

	fin := r.Now()
	rec.FinishedAt = fin
	rec.Evidence = out.Evidence
	rec.Offers = out.Offers
	rec.ContextRevision = out.ContextRevision
	rec.Model = out.Model
	rec.ToolCalls = out.ToolCalls
	rec.InputTokens = out.InputTokens
	rec.OutputTokens = out.OutputTokens

	var surface, urgent bool
	var notesAppend string
	updated, err := r.store.Update(id, func(cur *Goal) error {
		day := fin.In(loc).Format("2006-01-02")
		if cur.RunsDay != day {
			cur.RunsDay = day
			cur.RunsToday = 0
			cur.TokensToday = 0
		}
		cur.RunsToday++
		cur.TokensToday += rec.InputTokens + rec.OutputTokens
		if cur.Status != g.Status || !cur.UpdatedAt.Equal(g.UpdatedAt) {
			return errors.New("goal changed during run")
		}
		cur.DeferredFrom = nil
		if rec.DelayReason != "" {
			cur.LastGap = &CoverageGap{RunID: rec.ID, Due: *rec.ScheduledFor, Attempt: rec.StartedAt, Previous: rec.PreviousVerified, Reason: rec.DelayReason}
		}
		digest := ""
		if len(rec.Evidence) > 0 {
			keys := make([]string, 0, len(rec.Evidence))
			for _, ev := range rec.Evidence {
				if ev.Error == "" {
					keys = append(keys, ev.URL+" "+ev.Digest)
				}
			}
			sort.Strings(keys)
			if len(keys) > 0 {
				digest = SummaryHash(strings.Join(keys, "\n"))
			}
		}

		if execErr != nil {
			rec.Outcome = OutcomeError
			rec.Error = truncateRunes(execErr.Error(), 500)
			cur.ConsecutiveErrors++
			if cur.ConsecutiveErrors >= FailAfterErrors && cur.Status == StatusActive {
				cur.Status = StatusFailed
				rec.Summary = fmt.Sprintf("Stopped after %d failed runs in a row. Last error: %s", cur.ConsecutiveErrors, rec.Error)
				surface, urgent = true, true
			}
			cur.NextRunAt = fin.Add(ErrorBackoff(*cur, cur.ConsecutiveErrors))
			if at, ok := DailyTime(cur.DailyAt, fin, loc); ok && cur.NextRunAt.After(at) {
				cur.NextRunAt = at
			}
		} else {
			rep := out.Report
			rec.Outcome = rep.Outcome
			rec.Summary = strings.TrimSpace(rep.Summary)
			rec.Question = strings.TrimSpace(rep.Question)
			cur.ConsecutiveErrors = 0
			notesAppend = rep.NotesAppend
			switch rep.Outcome {
			case OutcomeProgress, OutcomeBlocked:
				surface = SummaryHash(rec.Summary) != cur.LastSurfacedHash
				if rep.Outcome == OutcomeProgress && digest != "" {
					surface = digest != cur.LastDigest
				}
				// A requested daily report is fresh on each local day even
				// when sources match. Routine nothing_new checks stay quiet.
				if rep.Outcome == OutcomeProgress && cur.DailyAt != "" && cur.Profile != "watch" && cur.Profile != "compare" && cur.LastSurfacedAt.In(loc).Format("2006-01-02") != fin.In(loc).Format("2006-01-02") {
					surface = true
				}
			case OutcomeNeedsUser:
				cur.Status = StatusNeedsUser
				cur.Question = rec.Question
				surface, urgent = true, true
			case OutcomeDone:
				cur.Status = StatusDone
				surface = true
			}
			if digest != "" && rep.Outcome != OutcomeBlocked && rep.Outcome != OutcomeNeedsUser {
				complete := true
				for _, offer := range rec.Offers {
					if offer.Error != "" {
						complete = false
					}
				}
				if complete {
					cur.LastVerified = &fin
				}
				cur.LastDigest = digest
			}
			repeat := out.Action != nil && cur.Action != nil && out.Action.Kind == cur.Action.Kind && out.Action.Target == cur.Action.Target && out.Action.Tool == cur.Action.Tool && (strings.TrimSpace(out.Action.Input) == strings.TrimSpace(cur.Action.Input) || strings.TrimSpace(out.Action.Input) == strings.TrimSpace(cur.Action.Original)) && (cur.Action.State == "done" || cur.Action.State == "denied")
			if repeat {
				rec.Outcome = OutcomeNothingNew
				rec.Summary = "Skipped a repeat of the last resolved proposal."
				surface = false
			} else if out.Action != nil && cur.Status == StatusActive {
				a := *out.Action
				a.At = fin
				a.ID = rec.ID
				a.State = "pending"
				cur.Action = &a
				rec.Action = &a
				rec.Outcome = OutcomeApproval
				cur.Status = StatusWaiting
				surface, urgent = true, true
			}
			if cur.Status == StatusActive || cur.Status == StatusPaused {
				cur.NextRunAt = NextRun(*cur, rep.NextCheck, fin, loc)
			}
		}
		if surface {
			text := rec.Summary
			if rec.Outcome == OutcomeNeedsUser && text == "" {
				text = rec.Question
			}
			cur.LastSurfaced = text
			cur.LastSurfacedAt = fin
			cur.LastSurfacedHash = SummaryHash(text)
		}
		rec.Surfaced = surface
		rec.NextRunAt = cur.NextRunAt
		lr := rec
		lr.ToolCalls = append([]string(nil), rec.ToolCalls...)
		cur.LastRun = &lr
		return nil
	})
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			r.store.warn(id, "Could not record the last check. Inspect this goal before retrying.")
			release()
			r.emit(Event{Kind: EventRunFinished, Goal: g, Run: rec})
		}
		return
	}
	if strings.TrimSpace(notesAppend) != "" {
		if err := r.store.AppendNotes(id, fin.In(loc).Format("2006-01-02 15:04")+" (run)", notesAppend); err != nil {
			r.store.warn(id, "Could not save working notes")
		}
	}
	if err := r.store.AppendRun(rec); err != nil {
		r.store.warn(id, "Could not save the check history. Check the data directory.")
	}
	release()
	r.emit(Event{Kind: EventRunFinished, Goal: updated, Run: rec, Surface: surface, Urgent: urgent})
}

func nextLocalMidnight(now time.Time, loc *time.Location) time.Time {
	l := now.In(loc)
	d := l.AddDate(0, 0, 1)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc).UTC()
}
