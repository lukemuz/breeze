package briefing

import (
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/inbox"
)

func selected(r Report) []Item {
	var rows []Item
	for _, it := range r.Items {
		if it.Section != "" && it.Review == "" {
			rows = append(rows, it)
		}
	}
	return rows
}

func TestCurrentGoalReplacesNotifications(t *testing.T) {
	s := Open(t.TempDir())
	now := time.Now()
	g := goals.Goal{ID: "g", Status: goals.StatusActive, NextRunAt: now.Add(-time.Hour),
		LastGap: &goals.CoverageGap{RunID: "a"}, LastRun: &goals.RunRecord{ID: "b", Outcome: goals.OutcomeBlocked, Summary: "Reconnect calendar"}}
	updates := []inbox.Item{
		{ID: "1", Kind: "job", CreatedAt: now},
		{ID: "2", Kind: "goal", GoalID: "g", Outcome: "blocked", CreatedAt: now.Add(-time.Hour)},
		{ID: "3", Kind: "goal", GoalID: "g", Outcome: "blocked", CreatedAt: now},
	}
	rows := func() []Item { return selected(s.Build(now, nil, []goals.Goal{g}, updates, nil, nil, nil)) }
	got := rows()
	if len(got) != 1 || got[0].Section != "needs" || got[0].Detail != "Reconnect calendar" {
		t.Fatal(got)
	}
	if err := s.Set(got[0].ID, "review", now); err != nil {
		t.Fatal(err)
	}
	g.LastRun.ID = "repeat"
	if got = rows(); len(got) != 0 {
		t.Fatal(got)
	}
	g.LastRun.Outcome = goals.OutcomeNothingNew
	g.NextRunAt = now.Add(time.Hour)
	if got = rows(); len(got) != 0 {
		t.Fatal("recovered check surfaced old blockers", got)
	}
	g.LastRun.Outcome = goals.OutcomeError
	if got = rows(); len(got) != 1 || got[0].Section != "health" {
		t.Fatal(got)
	}
	g.Status = goals.StatusFailed
	if got = rows(); len(got) != 1 || got[0].Section != "needs" {
		t.Fatal(got)
	}
}

func TestTodayLocalDateAndReminder(t *testing.T) {
	s := Open(t.TempDir())
	now := time.Date(2026, 1, 15, 22, 0, 0, 0, time.FixedZone("local", -5*3600))
	g := goals.Goal{ID: "g", Status: goals.StatusActive, NextRunAt: now.Add(48 * time.Hour)}
	updates := []inbox.Item{
		{ID: "older", Kind: "goal", GoalID: g.ID, Outcome: "progress", CreatedAt: now.Add(-time.Hour)},
		{ID: "latest", Kind: "goal", GoalID: g.ID, Outcome: "progress", CreatedAt: now.UTC(), Body: "Price dropped"},
	}
	rows := func(at time.Time) []Item { return selected(s.Build(at, nil, []goals.Goal{g}, updates, nil, nil, nil)) }
	got := rows(now)
	if len(got) != 1 || got[0].Section != "news" || got[0].Detail != "Price dropped" {
		t.Fatal(got)
	}
	tomorrow := now.Add(11 * time.Hour)
	if len(rows(tomorrow)) != 0 {
		t.Fatal("old update shown after midnight")
	}
	if err := s.Set(got[0].ID, "tomorrow", now); err != nil {
		t.Fatal(err)
	}
	if len(rows(now)) != 0 || len(rows(tomorrow.Add(-2*time.Hour))) != 0 {
		t.Fatal("snoozed item or older update visible")
	}
	if err := s.Set("another", "review", tomorrow); err != nil {
		t.Fatal(err)
	}
	if len(rows(tomorrow)) != 1 || len(rows(tomorrow.AddDate(0, 0, 1))) != 0 {
		t.Fatal("reminder must return only on its due day")
	}
	items := []Item{
		{Kind: "meeting", At: now.UTC()}, {Kind: "meeting", At: tomorrow}, {Kind: "possible"},
		{Kind: "follow", Due: "2026-01-15"}, {Kind: "follow", Due: "2026-01-16"},
	}
	agenda, later := 0, 0
	for _, it := range s.Build(now, nil, nil, nil, nil, nil, items).Items {
		switch it.Section {
		case "agenda":
			agenda++
		case "later":
			later++
		}
	}
	if agenda != 2 || later != 3 {
		t.Fatalf("agenda %d later %d", agenda, later)
	}
}
