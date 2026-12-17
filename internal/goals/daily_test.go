package goals

import (
	"testing"
	"time"
)

func TestDailyCheckStaysOnLocalClock(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, day := range []time.Time{time.Date(2026, 3, 7, 10, 34, 0, 0, loc), time.Date(2026, 10, 31, 18, 30, 0, 0, loc)} {
		next := NextRun(Goal{DailyAt: "08:00"}, "1h", day, loc)
		if next.In(loc).Format("15:04") != "08:00" || next.In(loc).Day() != day.AddDate(0, 0, 1).Day() {
			t.Fatal(next)
		}
	}
	gap, ok := DailyTime("02:30", time.Date(2026, 3, 8, 0, 0, 0, 0, loc), loc)
	if !ok || gap.In(loc).Format("15:04") != "03:00" {
		t.Fatal(gap)
	}
	for _, invalid := range []string{"8:00", "08:75", "24:00", "08:00 tomorrow"} {
		if _, ok := DailyTime(invalid, time.Now(), loc); ok {
			t.Fatal(invalid)
		}
	}
}

func TestDailyReportOncePerDate(t *testing.T) {
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	morning := report(OutcomeProgress, "No meetings today.")
	morning.Evidence = []Evidence{{URL: "mcp://@calendar/list_events", Digest: "empty"}}
	quiet := morning
	quiet.Report = Report{Outcome: OutcomeNothingNew}
	store, runner, _ := newTestRunner(t, &fakeExec{outs: []RunOutput{morning, morning, morning, quiet}}, &now)
	g, err := store.Create(Goal{Objective: "Every morning", DailyAt: "08:00"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		after time.Duration
		want  bool
	}{{0, true}, {time.Minute, false}, {24 * time.Hour, true}, {24 * time.Hour, false}} {
		now = now.Add(tc.after)
		if err := runner.RunNow(g.ID, "manual"); err != nil {
			t.Fatal(err)
		}
		runner.Wait()
		saved, _ := store.Get(g.ID)
		if saved.LastRun.Surfaced != tc.want {
			t.Fatalf("at %v got %+v", now, saved.LastRun)
		}
	}
}
