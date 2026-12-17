package briefing

import (
	"github.com/lukemuz/breeze/internal/notebook"
	"testing"
	"time"
)

func TestSnoozeAndOverdue(t *testing.T) {
	now := time.Date(2026, 12, 17, 8, 10, 0, 0, time.UTC)
	dir := t.TempDir()
	s := Open(dir)
	notes := []notebook.Note{{ID: "daily", Tasks: []notebook.Task{{Text: "Call", Due: "2026-12-17"}, {Text: "Call", Due: "2026-12-17", Line: 1}}}}
	items := func(at time.Time) []Item { return s.Build(at, notes, nil, nil, nil, nil, nil).Items }
	if len(items(now)) != 2 {
		t.Fatal("lost duplicate task")
	}
	var id string
	for _, it := range items(now) {
		if it.Line == 1 {
			id = it.ID
		}
	}
	if err := s.Set(id, "hour", now); err != nil {
		t.Fatal(err)
	}
	notes[0].Tasks[0].Done = true
	s = Open(dir)
	if items(now)[0].Review != "snoozed" || items(now.Add(time.Hour))[0].Review != "" {
		t.Fatal("snooze scope or expiry")
	}
	if err := s.Set(id, "review", now); err != nil {
		t.Fatal(err)
	}
	if items(now)[0].Review != "reviewed" || items(now.AddDate(0, 0, 1))[0].Review != "" {
		t.Fatal("new overdue state hidden")
	}
}
