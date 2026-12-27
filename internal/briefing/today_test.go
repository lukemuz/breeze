package briefing

import (
	"testing"
	"time"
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

func TestTodayShowsNewsFromChats(t *testing.T) {
	s := Open(t.TempDir())
	now := time.Date(2026, 1, 15, 22, 0, 0, 0, time.FixedZone("local", -5*3600))
	chat := Chat{ID: "c", Title: "Flights", Preview: "Price dropped", Updated: now, Told: now.UTC()}
	rows := func(at time.Time) []Item { return selected(s.Build(at, nil, []Chat{chat}, nil, nil, nil)) }
	got := rows(now)
	if len(got) != 1 || got[0].Section != "news" || got[0].Detail != "Price dropped" || got[0].Chat != "c" {
		t.Fatal(got)
	}
	tomorrow := now.Add(11 * time.Hour)
	if len(rows(tomorrow)) != 0 {
		t.Fatal("read news shown after midnight")
	}
	chat.Unread = true
	if len(rows(tomorrow)) != 1 {
		t.Fatal("unread news went missing")
	}
	if err := s.Set(got[0].ID, "review", now); err != nil {
		t.Fatal(err)
	}
	if len(rows(now)) != 0 {
		t.Fatal("reviewed news came back")
	}
	chat.Updated = tomorrow
	chat.Trouble = "Could not open the site"
	if got = rows(tomorrow); len(got) != 2 || got[0].Section != "health" || got[0].Detail != chat.Trouble {
		t.Fatal(got)
	}
}
