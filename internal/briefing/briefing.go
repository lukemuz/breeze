// Package briefing builds a local, model-free view of commitments.
// Review status is separate from the state of the underlying work.
package briefing

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/inbox"
	"github.com/lukemuz/breeze/internal/localfile"
	"github.com/lukemuz/breeze/internal/notebook"
)

type Item struct {
	// Section is empty for history that doesn't belong in the daily briefing.
	Section   string     `json:"section,omitempty"`
	AllDay    bool       `json:"all_day,omitempty"`
	Message   string     `json:"message,omitempty"`
	Account   string     `json:"account,omitempty"`
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Detail    string     `json:"detail,omitempty"`
	At        time.Time  `json:"at"`
	Goal      string     `json:"goal,omitempty"`
	Run       string     `json:"run,omitempty"`
	Note      string     `json:"note,omitempty"`
	Line      int        `json:"line"`
	Revision  string     `json:"revision,omitempty"`
	Due       string     `json:"due,omitempty"`
	Scheduled *time.Time `json:"scheduled,omitempty"`
	Verified  *time.Time `json:"verified,omitempty"`
	Next      *time.Time `json:"next,omitempty"`
	Source    string     `json:"source,omitempty"`
	Review    string     `json:"review,omitempty"`
	Until     *time.Time `json:"until,omitempty"`
}
type Report struct {
	AsOf  time.Time `json:"as_of"`
	Day   string    `json:"day"`
	Items []Item    `json:"items"`
}

func Key(fields ...any) string {
	raw, _ := json.Marshal(fields)
	return fmt.Sprintf("%x", sha256.Sum256(raw))[:32]
}

type Mark struct {
	Reviewed bool       `json:"reviewed"`
	Until    *time.Time `json:"until,omitempty"`
	Changed  time.Time  `json:"changed"`
}
type Store struct {
	mu      sync.Mutex
	path    string
	marks   map[string]Mark
	problem string
}

func Open(dir string) *Store {
	s := &Store{path: filepath.Join(dir, "briefing.json"), marks: map[string]Mark{}}
	err := localfile.Read(s.path, &s.marks)
	if !errors.Is(err, os.ErrNotExist) && (err != nil || s.marks == nil) {
		s.problem = "Review history is unreadable. Restore briefing.json or move it aside and restart."
		s.marks = map[string]Mark{}
	}
	return s
}
func (s *Store) Set(id, action string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.problem != "" {
		return errors.New(s.problem)
	}
	// Keep expired reminders through their due day so a snoozed report
	// from yesterday stays visible after another item is reviewed.
	today := now.Format(time.DateOnly)
	next := map[string]Mark{}
	for key, m := range s.marks {
		if key != id && (m.Reviewed || m.Until != nil && m.Until.In(now.Location()).Format(time.DateOnly) >= today) {
			next[key] = m
		}
	}
	m := Mark{Changed: now}
	switch action {
	case "review":
		m.Reviewed = true
	case "hour":
		v := now.Add(time.Hour)
		m.Until = &v
	case "tomorrow":
		v := time.Date(now.Year(), now.Month(), now.Day()+1, 8, 0, 0, 0, now.Location())
		m.Until = &v
	case "restore":
	default:
		return errors.New("unknown review action")
	}
	if action != "restore" {
		next[id] = m
	}
	if len(next) > 4096 {
		var oldest string
		for k, v := range next {
			if k != id && (oldest == "" || v.Changed.Before(next[oldest].Changed)) {
				oldest = k
			}
		}
		delete(next, oldest)
	}
	if err := localfile.Save(s.path, next); err != nil {
		return err
	}
	s.marks = next
	return nil
}

func (s *Store) Build(now time.Time, notes []notebook.Note, gs []goals.Goal, updates []inbox.Item, pending []approvals.Item, problems map[string]string, extra []Item) Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := Report{AsOf: now, Day: now.Format("2006-01-02"), Items: []Item{}}
	add := func(it Item) {
		switch it.Kind {
		case "decision":
			it.Section = "needs"
		case "task":
			it.Section = "agenda"
		case "meeting":
			it.Section = "later"
			if it.At.In(now.Location()).Format(time.DateOnly) <= r.Day {
				it.Section = "agenda"
			}
		case "follow", "possible":
			it.Section = "later"
			if it.Due != "" && it.Due <= r.Day {
				it.Section = "agenda"
			}
		case "warning":
			it.Section = "health"
		}
		if m, ok := s.marks[it.ID]; ok && it.Kind != "decision" && it.Kind != "warning" {
			if m.Reviewed {
				it.Review = "reviewed"
			} else if m.Until != nil && m.Until.After(now) {
				it.Review = "snoozed"
				it.Until = m.Until
			}
		}
		r.Items = append(r.Items, it)
	}
	if s.problem != "" {
		add(Item{Kind: "warning", ID: Key("marks"), Title: s.problem, At: now})
	}
	for k, v := range problems {
		add(Item{ID: Key("problem", k, v), Kind: "warning", Title: v, Detail: k, At: now})
	}
	for _, a := range pending {
		at, _ := time.Parse(time.RFC3339, a.CreatedAt)
		add(Item{Kind: "decision", ID: Key(a.ID), Title: a.Title, At: at})
	}
	for _, n := range notes {
		if n.Archived {
			continue
		}
		seen := map[string]int{}
		for _, t := range n.Tasks {
			if t.Due == "" || t.Due > r.Day {
				continue
			}
			key := Key(n.ID, t.Text, t.Due)
			seen[key]++
			if t.Done {
				continue
			}
			// A due task becomes relevant again when it turns overdue.
			add(Item{ID: Key("task", key, seen[key], t.Due < r.Day), Kind: "task", Title: t.Text, Detail: n.Title, At: n.Updated, Note: n.ID, Line: t.Line, Revision: n.Revision, Due: t.Due})
		}
	}
	byID := map[string]goals.Goal{}
	// Pick the newest report before applying review marks. Acknowledging it
	// must never uncover an older report for the same goal.
	latest := map[string]inbox.Item{}
	for _, u := range updates {
		if prev, ok := latest[u.GoalID]; u.GoalID != "" && !u.Dismissed && (!ok || u.CreatedAt.After(prev.CreatedAt)) {
			latest[u.GoalID] = u
		}
	}
	for _, g := range gs {
		byID[g.ID] = g
		base := Item{Title: g.Title, Goal: g.ID, At: g.UpdatedAt, Source: g.Source, Verified: g.LastVerified}
		if g.Status == goals.StatusActive {
			base.Next = &g.NextRunAt
		}
		if g.LastRun != nil {
			base.Run = g.LastRun.ID
			base.At = g.LastRun.FinishedAt
		}
		if g.Status == goals.StatusWaiting || g.Status == goals.StatusNeedsUser {
			it := base
			it.Kind = "decision"
			it.ID = Key(g.ID, g.Status, base.Run, g.Question)
			it.Detail = g.Question
			if g.Status == goals.StatusWaiting && g.Action != nil {
				it.ID = Key(g.ID, g.Action.ID)
				it.Detail = g.Action.Kind
			}
			add(it)
		}
		if gap := g.LastGap; gap != nil {
			it := base
			it.Kind = "gap"
			it.ID = Key(g.ID, "gap", gap.RunID)
			it.Run = gap.RunID
			it.Scheduled = &gap.Due
			it.Verified = gap.Previous
			it.At = gap.Attempt
			it.Detail = "Check ran late. Changes during the gap are unknown."
			if gap.Reason == "budget" {
				it.Detail = "Daily budget delayed this check. Changes during the gap are unknown."
			}
			add(it)
		}
		if g.Status != goals.StatusActive && g.Status != goals.StatusFailed {
			continue
		}
		// Render one current problem, even if repeated checks no longer
		// produce notifications or the original report has left the inbox.
		if g.LastRun != nil && g.LastRun.Outcome == goals.OutcomeBlocked {
			it := base
			it.Section, it.Kind, it.Detail = "needs", "blocked", g.LastRun.Summary
			it.ID = Key("blocked", g.ID, g.LastSurfacedAt, it.Detail)
			add(it)
		} else if g.LastRun != nil && g.LastRun.Outcome == goals.OutcomeError {
			it := base
			it.Section = "health"
			if g.Status == goals.StatusFailed {
				it.Section = "needs"
			}
			it.Kind = "failure"
			it.Detail = g.LastRun.Error
			it.ID = Key(g.ID, "failed", it.Run)
			add(it)
		} else if g.DeferredFrom != nil {
			it := base
			it.Section = "health"
			it.ID = Key(g.ID, "deferred", g.DeferredFrom)
			it.Kind = "delay"
			it.Detail = "Daily budget reached. Check deferred."
			it.Scheduled = g.DeferredFrom
			it.At = *g.DeferredFrom
			add(it)
		} else if g.Status == goals.StatusActive && now.Sub(g.NextRunAt) > time.Minute {
			it := base
			it.Section = "health"
			it.ID = Key(g.ID, "late", g.NextRunAt)
			it.Kind = "delay"
			it.Detail = "Overdue. Awaiting a new result."
			it.Scheduled = &g.NextRunAt
			it.Next = nil
			it.At = g.NextRunAt
			add(it)
		}
	}
	for _, u := range updates {
		if u.Dismissed || u.Title == "Breeze is ready" && u.Kind == "notice" {
			continue
		}
		g := byID[u.GoalID]
		if g.Status == goals.StatusFailed && u.Outcome == string(goals.OutcomeError) {
			continue
		}
		it := Item{ID: Key("inbox", u.ID), Title: u.Title, Detail: u.Body, At: u.CreatedAt, Goal: u.GoalID, Run: u.RunID, Kind: "update", Source: g.Source, Verified: u.Verified}
		if u.Kind == "notice" {
			it.Section = "health"
		} else if g.ID != "" && latest[g.ID].ID == u.ID {
			mark := s.marks[it.ID]
			fresh := u.CreatedAt.In(now.Location()).Format(time.DateOnly) == r.Day ||
				mark.Until != nil && mark.Until.In(now.Location()).Format(time.DateOnly) >= r.Day
			switch {
			case g.Status == goals.StatusPaused && g.Action != nil && u.RunID == g.Action.ID+"-result" && u.Outcome == string(goals.OutcomeBlocked):
				it.Section = "needs"
			case fresh && (g.Status == goals.StatusActive || g.Status == goals.StatusDone) &&
				(u.Outcome == string(goals.OutcomeProgress) || u.Outcome == string(goals.OutcomeDone)) &&
				(g.LastRun == nil || g.LastRun.Outcome != goals.OutcomeBlocked && g.LastRun.Outcome != goals.OutcomeError):
				it.Section = "news"
			}
		}
		if g.Status == goals.StatusActive {
			it.Next = &g.NextRunAt
		}
		add(it)
	}
	for _, it := range extra {
		add(it)
	}
	sort.SliceStable(r.Items, func(i, j int) bool {
		a, b := r.Items[i], r.Items[j]
		if a.Kind == "meeting" && b.Kind == "meeting" && !a.At.Equal(b.At) {
			return a.At.Before(b.At)
		}
		if a.Kind == b.Kind && a.Due != b.Due {
			return a.Due < b.Due
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.At.Equal(b.At) {
			return a.ID < b.ID
		}
		return a.At.After(b.At)
	})
	return r
}
