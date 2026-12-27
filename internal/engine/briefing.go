package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/luft"
)

// BriefingReport builds the complete local Today report from all stores.
func (e *Engine) BriefingReport(now time.Time) briefing.Report {
	return e.briefingReport(now, true)
}

func (e *Engine) briefingReport(now time.Time, includeAccounts bool) briefing.Report {
	problems := map[string]string{}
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
	var active []briefing.Chat
	list, err := e.Chats.List(context.Background(), false)
	if err != nil {
		problems["chats"] = "Cannot check your chats. " + err.Error()
	}
	for _, c := range list {
		if !c.Unread && c.Follow == nil {
			continue
		}
		b := briefing.Chat{ID: c.ID, Title: cmp.Or(c.Name(), "Chat"), Preview: plainReport(c.Preview), Updated: c.Updated, Unread: c.Unread}
		if c.Follow != nil {
			for _, check := range c.Follow.Log {
				if check.Told {
					b.Told = check.At
				}
				b.Trouble = check.Trouble
			}
		}
		active = append(active, b)
	}
	return e.Briefing.Build(now, notes, active, e.Inbox.Active(), e.Approvals.ListPending(), problems, extra)
}

type chatBriefingItem struct {
	Kind    string    `json:"kind"`
	Title   string    `json:"title"`
	Detail  string    `json:"detail,omitempty"`
	At      time.Time `json:"at"`
	Chat    string    `json:"chat,omitempty"`
	Note    string    `json:"note,omitempty"`
	Due     string    `json:"due,omitempty"`
	Overdue bool      `json:"overdue,omitempty"`
	Review  string    `json:"review,omitempty"`
}

type chatBriefingResult struct {
	Day             string             `json:"day"`
	AsOf            time.Time          `json:"as_of"`
	Items           []chatBriefingItem `json:"items"`
	HiddenCount     int                `json:"hidden_count,omitempty"`
	HiddenDecisions int                `json:"hidden_decisions,omitempty"`
}

// briefingBinding gives Main Chat a strictly filtered view of Today.
// Private notes and local calendar/mail accounts are never
// disclosed to the model; only opaque counts are returned so the assistant
// can point the user to Today when private items need attention.
func (e *Engine) briefingBinding(session string) luft.ToolBinding {
	type in struct {
		IncludeReviewed bool `json:"include_reviewed"`
	}
	t, fn := luft.NewTypedTool(
		"briefing_read",
		"Read the permitted items in Today: due tasks from shared notes, plus chats with news or trouble. Private items are reported only as counts.",
		luft.Object(
			luft.Boolean("include_reviewed", "Include snoozed and reviewed items (default false)."),
		),
		func(ctx context.Context, req in) (string, error) {
			rep := e.BriefingReport(time.Now())
			folder := e.scope(session)
			items := rep.Items[:0]
			for _, it := range rep.Items {
				if it.Note != "" {
					n, err := e.Notebook.Get(it.Note)
					if err != nil || folder != "" && n.Project != folder {
						continue
					}
				}
				if it.Chat != "" {
					c, err := e.Chats.Get(ctx, it.Chat)
					if err != nil || folder != "" && c.Folder != folder {
						continue
					}
				}
				items = append(items, it)
			}
			rep.Items = items
			out := e.sharedBriefing(rep, req.IncludeReviewed)
			b, err := json.Marshal(out)
			return string(b), err
		},
	)
	return luft.ToolBinding{Tool: t, Func: fn, Meta: luft.ToolMetadata{Source: "briefing", ReadOnly: true}}
}

// sharedBriefing is the common access boundary for Chat and Today summaries.
func (e *Engine) sharedBriefing(rep briefing.Report, includeReviewed bool) chatBriefingResult {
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
		case "failure", "update":
			if it.Chat == "" {
				out.HiddenCount++
				continue
			}
			out.Items = append(out.Items, chatBriefingItem{
				Kind: it.Kind, Title: it.Title, Detail: oneLine(it.Detail, 300), At: it.At, Chat: it.Chat, Review: it.Review,
			})
		default:
			// Local calendar/mail accounts, approvals and warnings stay private.
			out.HiddenCount++
			if it.Kind == "decision" {
				out.HiddenDecisions++
			}
		}
	}
	return out
}
