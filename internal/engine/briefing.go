package engine

import (
	"context"
	"encoding/json"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/luft"
)

// BriefingReport builds the complete local Today report from all stores.
func (e *Engine) BriefingReport(now time.Time) briefing.Report {
	return e.briefingReport(now, true)
}

func (e *Engine) briefingReport(now time.Time, includeAccounts bool) briefing.Report {
	problems := e.Goals.Issues()
	notes, err := e.Notebook.List()
	if err != nil {
		problems["notebook"] = "Cannot check deadlines. " + err.Error()
	}
	var extra []briefing.Item
	if includeAccounts {
		extra, err = e.Agenda.Brief(now)
		if err != nil {
			problems["accounts"] = err.Error()
		}
	}
	return e.Briefing.Build(now, notes, e.Goals.List(), e.Inbox.Active(), e.Approvals.ListPending(), problems, extra)
}

type chatBriefingItem struct {
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Detail    string     `json:"detail,omitempty"`
	At        time.Time  `json:"at"`
	Goal      string     `json:"goal,omitempty"`
	Note      string     `json:"note,omitempty"`
	Due       string     `json:"due,omitempty"`
	Overdue   bool       `json:"overdue,omitempty"`
	Scheduled *time.Time `json:"scheduled,omitempty"`
	Verified  *time.Time `json:"verified,omitempty"`
	Next      *time.Time `json:"next,omitempty"`
	Review    string     `json:"review,omitempty"`
}

type chatBriefingResult struct {
	Day             string             `json:"day"`
	AsOf            time.Time          `json:"as_of"`
	Items           []chatBriefingItem `json:"items"`
	HiddenCount     int                `json:"hidden_count,omitempty"`
	HiddenDecisions int                `json:"hidden_decisions,omitempty"`
}

// briefingBinding gives Main Chat a strictly filtered view of Today.
// Private notes, local calendar/mail accounts and scoped goals are never
// disclosed to the model; only opaque counts are returned so the assistant
// can point the user to Today when private items need attention.
func (e *Engine) briefingBinding() luft.ToolBinding {
	type in struct {
		IncludeReviewed bool `json:"include_reviewed"`
	}
	t, fn := luft.NewTypedTool(
		"briefing_read",
		"Read the permitted items in Today: due tasks from shared notes, plus decisions, open questions, current problems and today's updates from visible goals. Private items are reported only as counts. Use goal_read for history.",
		luft.Object(
			luft.Boolean("include_reviewed", "Include snoozed and reviewed items (default false)."),
		),
		func(_ context.Context, req in) (string, error) {
			rep := e.BriefingReport(time.Now())
			out := e.sharedBriefing(rep, req.IncludeReviewed)
			b, err := json.Marshal(out)
			return string(b), err
		},
	)
	return luft.ToolBinding{Tool: t, Func: fn, Meta: luft.ToolMetadata{Source: "briefing", ReadOnly: true}}
}

// sharedBriefing is the common access boundary for Chat and Today summaries.
func (e *Engine) sharedBriefing(rep briefing.Report, includeReviewed bool) chatBriefingResult {
	goalsByID := map[string]goals.Goal{}
	for _, g := range e.Goals.List() {
		goalsByID[g.ID] = g
	}
	out := chatBriefingResult{
		Day:   rep.Day,
		AsOf:  rep.AsOf,
		Items: []chatBriefingItem{},
	}
	for _, it := range rep.Items {
		if it.Section == "" || it.Section == "later" || !includeReviewed && it.Review != "" {
			continue
		}
		switch it.Kind {
		case "task":
			if it.Note == "" {
				out.HiddenCount++
				continue
			}
			if _, err := e.chatNote(it.Note); err != nil {
				out.HiddenCount++
				continue
			}
			out.Items = append(out.Items, chatBriefingItem{
				Kind:    it.Kind,
				Title:   it.Title,
				Detail:  it.Detail,
				At:      it.At,
				Note:    it.Note,
				Due:     it.Due,
				Overdue: it.Due != "" && it.Due < rep.Day,
				Review:  it.Review,
			})
		case "decision", "blocked", "delay", "failure", "update":
			g, ok := goalsByID[it.Goal]
			if !ok || !e.chatGoalVisible(MainSession, g) {
				out.HiddenCount++
				if it.Kind == "decision" {
					out.HiddenDecisions++
				}
				continue
			}
			item := chatBriefingItem{
				Kind:      it.Kind,
				Title:     it.Title,
				At:        it.At,
				Goal:      it.Goal,
				Scheduled: it.Scheduled,
				Verified:  it.Verified,
				Next:      it.Next,
				Review:    it.Review,
			}
			if !g.PrivateContext() {
				item.Detail = oneLine(it.Detail, 300)
			}
			out.Items = append(out.Items, item)
		default:
			// Local calendar/mail accounts, warnings and non-goal items stay private.
			out.HiddenCount++
			if it.Kind == "decision" {
				out.HiddenDecisions++
			}
		}
	}
	return out
}
