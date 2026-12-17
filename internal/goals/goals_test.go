package goals

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeExec struct {
	mu    sync.Mutex
	outs  []RunOutput
	errs  []error
	calls []RunInput
}

func (f *fakeExec) run(_ context.Context, in RunInput) (RunOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, in)
	i := len(f.calls) - 1
	var err error
	if i < len(f.errs) {
		err = f.errs[i]
	}
	if i < len(f.outs) {
		return f.outs[i], err
	}
	return RunOutput{}, err
}

func newTestRunner(t *testing.T, ex *fakeExec, clock *time.Time) (*Store, *Runner, *[]Event) {
	t.Helper()
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.now = func() time.Time { return *clock }
	var evMu sync.Mutex
	var events []Event
	r := NewRunner(st, ex.run, func(ev Event) {
		evMu.Lock()
		events = append(events, ev)
		evMu.Unlock()
	})
	r.Now = func() time.Time { return *clock }
	r.Loc = time.UTC
	return st, r, &events
}

func report(o Outcome, summary string) RunOutput {
	return RunOutput{Report: Report{Outcome: o, Summary: summary}, Model: "m"}
}

func TestStoreCRUDAndPersistence(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Create(Goal{Title: "x"}); err == nil {
		t.Fatal("expected error without objective")
	}
	g, err := st.Create(Goal{Objective: "Watch the Tauri changelog for v3", Tools: []string{"web", "bogus", "web"}})
	if err != nil {
		t.Fatal(err)
	}
	if g.Title == "" || g.Status != StatusActive || len(g.Tools) != 1 || g.MinInterval.D() != DefaultMinInterval || g.MaxInterval.D() != DefaultMaxInterval {
		t.Fatalf("defaults not applied: %+v", g)
	}
	if err := st.AppendNotes(g.ID, "h", "remember this"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxRunLines+5; i++ {
		if err := st.AppendRun(RunRecord{ID: "r", GoalID: g.ID, Outcome: OutcomeNothingNew}); err != nil {
			t.Fatal(err)
		}
	}

	st2, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	g2, err := st2.Get(g.ID)
	if err != nil || g2.Objective != g.Objective {
		t.Fatalf("reload failed: %v %+v", err, g2)
	}
	notes, _ := st2.Notes(g.ID)
	if !strings.Contains(notes, "remember this") {
		t.Fatalf("notes lost: %q", notes)
	}
	runs, _ := st2.Runs(g.ID, 0)
	if len(runs) != maxRunLines {
		t.Fatalf("expected runs trimmed to %d, got %d", maxRunLines, len(runs))
	}
	if _, err := st2.Get("g_../../etc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for bad id")
	}
	if err := st2.Delete(g.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "goals", g.ID)); !os.IsNotExist(err) {
		t.Fatalf("goal dir should be removed")
	}
}

func TestRunnerOutcomesDedupeAndScheduling(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	ex := &fakeExec{outs: []RunOutput{
		{Report: Report{Outcome: OutcomeProgress, Summary: "Found it", NotesAppend: "fact A", NextCheck: "1m"}},
		{Report: Report{Outcome: OutcomeProgress, Summary: "  found   IT "}}, // same after normalization
		{Report: Report{Outcome: OutcomeNothingNew, NextCheck: "30d"}},
		{Report: Report{Outcome: OutcomeNeedsUser, Summary: "Two options", Question: "Which one?"}},
	}}
	st, r, events := newTestRunner(t, ex, &now)
	g, _ := st.Create(Goal{Objective: "o", MinInterval: Duration(time.Hour), MaxInterval: Duration(6 * time.Hour)})

	if n := r.DispatchDue(context.Background()); n != 1 {
		t.Fatalf("expected 1 due goal, got %d", n)
	}
	r.Wait()
	got, _ := st.Get(g.ID)
	if !got.NextRunAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("next_check 1m should clamp to min interval, got %v", got.NextRunAt)
	}
	notes, _ := st.Notes(g.ID)
	if !strings.Contains(notes, "fact A") {
		t.Fatalf("notes_append missing: %q", notes)
	}
	if n := r.DispatchDue(context.Background()); n != 0 {
		t.Fatalf("goal should not be due yet")
	}

	_ = r.RunNow(g.ID, "manual")
	r.Wait()
	_ = r.RunNow(g.ID, "manual")
	r.Wait()
	got, _ = st.Get(g.ID)
	if !got.NextRunAt.Equal(now.Add(6 * time.Hour)) {
		t.Fatalf("next_check 30d should clamp to max interval, got %v", got.NextRunAt)
	}

	_ = r.RunNow(g.ID, "manual")
	r.Wait()
	got, _ = st.Get(g.ID)
	if got.Status != StatusNeedsUser || got.Question != "Which one?" {
		t.Fatalf("expected needs_user, got %s %q", got.Status, got.Question)
	}

	surfaced := 0
	for _, ev := range *events {
		if ev.Kind == EventRunFinished && ev.Surface {
			surfaced++
		}
	}
	if surfaced != 2 { // "Found it" once + needs_user
		t.Fatalf("expected 2 surfaced runs, got %d", surfaced)
	}
	if len(ex.calls) != 4 || len(ex.calls[3].Recent) != 3 {
		t.Fatalf("executor should receive recent runs, got %d calls", len(ex.calls))
	}
}

func TestRunnerErrorsBackoffAndFail(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	boom := errors.New("provider down")
	ex := &fakeExec{errs: []error{boom, boom, boom}}
	st, r, events := newTestRunner(t, ex, &now)
	g, _ := st.Create(Goal{Objective: "o", MinInterval: Duration(10 * time.Minute), MaxInterval: Duration(time.Hour)})

	wantDelays := []time.Duration{10 * time.Minute, 20 * time.Minute, 40 * time.Minute}
	for i := 0; i < 3; i++ {
		_ = r.RunNow(g.ID, "manual")
		r.Wait()
		got, _ := st.Get(g.ID)
		if i < 2 && !got.NextRunAt.Equal(now.Add(wantDelays[i])) {
			t.Fatalf("error %d: expected backoff %v, got %v", i+1, wantDelays[i], got.NextRunAt.Sub(now))
		}
	}
	got, _ := st.Get(g.ID)
	if got.Status != StatusFailed || got.LastRun.Outcome != OutcomeError {
		t.Fatalf("expected failed, got %s", got.Status)
	}
	last := (*events)[len(*events)-1]
	if !last.Surface || !last.Urgent {
		t.Fatalf("failure should surface urgently: %+v", last)
	}
	// Run now on a failed goal is a retry.
	ex.mu.Lock()
	ex.outs = make([]RunOutput, 4)
	ex.outs[3] = report(OutcomeNothingNew, "")
	ex.mu.Unlock()
	if err := r.RunNow(g.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	r.Wait()
	got, _ = st.Get(g.ID)
	if got.Status != StatusActive || got.ConsecutiveErrors != 0 {
		t.Fatalf("retry should resume the goal, got %s errors=%d", got.Status, got.ConsecutiveErrors)
	}
}

func TestRunnerRejectsInvalidReportsAndBudget(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	ex := &fakeExec{outs: []RunOutput{
		{Report: Report{Outcome: OutcomeNeedsUser, Summary: "x"}}, // missing question
	}}
	st, r, _ := newTestRunner(t, ex, &now)
	g, _ := st.Create(Goal{Objective: "o", Budget: Budget{MaxRunsPerDay: 1}})
	_ = r.RunNow(g.ID, "manual")
	r.Wait()
	got, _ := st.Get(g.ID)
	if got.LastRun.Outcome != OutcomeError || !strings.Contains(got.LastRun.Error, "question is required") {
		t.Fatalf("invalid report should be an error, got %+v", got.LastRun)
	}

	// Budget exhausted: due goal is postponed to after local midnight.
	_, _ = st.Update(g.ID, func(cur *Goal) error { cur.NextRunAt = now; return nil })
	if n := r.DispatchDue(context.Background()); n != 0 {
		t.Fatalf("budget exhausted: expected no run, got %d", n)
	}
	got, _ = st.Get(g.ID)
	if want := time.Date(2026, 12, 17, 0, 5, 0, 0, time.UTC); !got.NextRunAt.Equal(want) {
		t.Fatalf("expected postponement to %v, got %v", want, got.NextRunAt)
	}
}

func TestRunNowGuards(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	block := make(chan struct{})
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := NewRunner(st, func(ctx context.Context, in RunInput) (RunOutput, error) {
		<-block
		return report(OutcomeNothingNew, ""), nil
	}, nil)
	r.Now = func() time.Time { return now }
	g, _ := st.Create(Goal{Objective: "o"})
	if err := r.RunNow(g.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := r.RunNow(g.ID, ""); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("expected ErrAlreadyRunning, got %v", err)
	}
	close(block)
	r.Wait()
	_, _ = st.Update(g.ID, func(cur *Goal) error { cur.Status = StatusDone; return nil })
	if err := r.RunNow(g.ID, ""); !errors.Is(err, ErrGoalDone) {
		t.Fatalf("expected ErrGoalDone, got %v", err)
	}
}

func TestParseNextCheck(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	cases := map[string]time.Time{
		"2h":                   now.Add(2 * time.Hour),
		"in 90m":               now.Add(90 * time.Minute),
		"1d":                   now.Add(24 * time.Hour),
		"tomorrow":             time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC),
		"tomorrow 07:30":       time.Date(2026, 12, 17, 7, 30, 0, 0, time.UTC),
		"18:00":                time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC),
		"08:00":                time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC),
		"2026-12-20T10:00:00Z": time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
	}
	for in, want := range cases {
		got, ok := ParseNextCheck(in, now, time.UTC)
		if !ok || !got.Equal(want) {
			t.Errorf("ParseNextCheck(%q) = %v,%v want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "whenever", "soonish"} {
		if _, ok := ParseNextCheck(bad, now, time.UTC); ok {
			t.Errorf("ParseNextCheck(%q) should fail", bad)
		}
	}
}

func TestMigrateLegacy(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"watchers":[{"id":"w1","title":"News","prompt":"Check HN","interval_minutes":120,"enabled":true,"last_run_at":"2026-12-16T10:00:00Z"},
	{"id":"w2","title":"Off","prompt":"Paused one","interval_minutes":30,"enabled":false}],
	"briefing":[{"id":"br_welcome","title":"hi"},{"id":"b2","kind":"job","title":"Job done","body":"report"},{"id":"b3","title":"old","dismissed":true}]}`
	if err := os.WriteFile(filepath.Join(dir, "scheduler.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := OpenStore(dir)
	briefs, migrated, err := MigrateLegacy(dir, st)
	if err != nil || !migrated {
		t.Fatalf("migrate: %v %v", migrated, err)
	}
	gs := st.List()
	if len(gs) != 2 {
		t.Fatalf("expected 2 goals, got %d", len(gs))
	}
	var news Goal
	for _, g := range gs {
		if g.Title == "News" {
			news = g
		}
	}
	if news.MinInterval.D() != 2*time.Hour || news.MaxInterval.D() != 2*time.Hour || !news.HasTool(ToolWeb) ||
		!news.NextRunAt.Equal(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("watcher cadence not preserved: %+v", news)
	}
	if len(briefs) != 1 || briefs[0].Title != "Job done" {
		t.Fatalf("expected only the live non-welcome briefing, got %+v", briefs)
	}
	if _, err := os.Stat(filepath.Join(dir, "scheduler.json.migrated")); err != nil {
		t.Fatalf("legacy file should be renamed: %v", err)
	}
	if _, migrated, _ := MigrateLegacy(dir, st); migrated {
		t.Fatalf("second migration should be a no-op")
	}
}

func TestDurationHuman(t *testing.T) {
	cases := map[time.Duration]string{
		30 * time.Minute:   "30m",
		6 * time.Hour:      "6h",
		24 * time.Hour:     "1d",
		7 * 24 * time.Hour: "1w",
		90 * time.Minute:   "90m",
	}
	for d, want := range cases {
		if got := Duration(d).Human(); got != want {
			t.Errorf("Duration(%v).Human() = %q, want %q", d, got, want)
		}
	}
}

func TestManualTokenLimitResetsNextDay(t *testing.T) {
	now := time.Date(2026, 12, 16, 23, 0, 0, 0, time.UTC)
	out := report(OutcomeNothingNew, "")
	out.InputTokens = 7
	out.OutputTokens = 4
	ex := &fakeExec{outs: []RunOutput{out, out}}
	store, r, _ := newTestRunner(t, ex, &now)
	goal, err := store.Create(Goal{Objective: "check", Budget: Budget{MaxTokensPerDay: 10}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := r.RunNow(goal.ID, "manual"); err != nil {
			t.Fatal(err)
		}
		r.Wait()
		g, _ := store.Get(goal.ID)
		if g.TokensToday != 11 || g.RunsToday != 1 {
			t.Fatal(g)
		}
		if err := r.RunNow(goal.ID, "manual"); err == nil {
			t.Fatal("budget bypassed")
		}
		now = now.Add(24 * time.Hour)
	}
}

func TestWeekendGapSurvivesRecovery(t *testing.T) {
	now := time.Date(2026, 12, 18, 18, 0, 0, 0, time.UTC)
	friday := now
	due := friday.Add(6 * time.Hour)
	checked := report(OutcomeProgress, "Changed")
	checked.Evidence = []Evidence{{URL: "https://example.org", Digest: "abc"}}
	ex := &fakeExec{outs: []RunOutput{checked, checked, checked}}
	st, r, _ := newTestRunner(t, ex, &now)
	g, err := st.Create(Goal{Objective: "Check prices", LastVerified: &friday, NextRunAt: due})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(62 * time.Hour)
	if r.DispatchDue(context.Background()) != 1 {
		t.Fatal("overdue goal not started")
	}
	r.Wait()
	monday := now
	now = now.Add(10 * time.Minute)
	if err := r.RunNow(g.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	r.Wait()
	again, err := OpenStore(filepath.Dir(st.Dir()))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := again.Get(g.ID)
	gap := got.LastGap
	if gap == nil || !gap.Due.Equal(due) || !gap.Attempt.Equal(monday) || !gap.Previous.Equal(friday) || gap.Reason != "late" {
		t.Fatalf("lost weekend gap %+v", got)
	}
	history, err := again.Runs(g.ID, 10)
	if err != nil || len(history) != 2 || !history[0].ScheduledFor.Equal(due) || history[1].ScheduledFor != nil {
		t.Fatalf("history %+v %v", history, err)
	}
}

func TestBudgetDelayRetainsOriginalDeadline(t *testing.T) {
	now := time.Date(2026, 12, 18, 18, 0, 0, 0, time.UTC)
	due := now
	st, r, _ := newTestRunner(t, &fakeExec{outs: []RunOutput{report(OutcomeNothingNew, "")}}, &now)
	g, _ := st.Create(Goal{Objective: "Budget", RunsToday: 1, RunsDay: "2026-12-18", Budget: Budget{MaxRunsPerDay: 1}})
	if r.DispatchDue(context.Background()) != 0 {
		t.Fatal("ignored budget")
	}
	postponed, _ := st.Get(g.ID)
	if postponed.DeferredFrom == nil || !postponed.DeferredFrom.Equal(due) {
		t.Fatal("missing deferral")
	}
	now = postponed.NextRunAt
	r.DispatchDue(context.Background())
	r.Wait()
	after, _ := st.Get(g.ID)
	if after.DeferredFrom != nil || after.LastGap == nil || after.LastGap.Reason != "budget" || !after.LastRun.ScheduledFor.Equal(due) {
		t.Fatal(after)
	}
}
