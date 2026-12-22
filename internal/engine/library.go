package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/luft"
)

func (e *Engine) ProjectList() ([]projects.Project, error) {
	notes, err := e.Notebook.List()
	if err != nil {
		return nil, err
	}
	return e.projectList(notes, e.Goals.List(), true)
}

func (e *Engine) projectList(notes []notebook.Note, gs []goals.Goal, includeEmpty bool) ([]projects.Project, error) {
	var names []string
	for _, n := range notes {
		if !n.Archived {
			names = append(names, n.Project)
		}
	}
	for _, g := range gs {
		names = append(names, g.Project)
	}
	return e.Projects.List(names, includeEmpty)
}

// Main Chat can manage a follow-up it created against a still-shared note.
// A project never unlocks scoped sources, working notes or run summaries.
func (e *Engine) chatGoalVisible(session string, g goals.Goal) bool {
	if !g.PrivateContext() {
		return true
	}
	if !isGeneralChat(session) || g.CreatedBy != "assistant" || g.NoteID == "" || g.PassageHash != "" || g.HasRestrictedSources() {
		return false
	}
	n, err := e.chatNote(g.NoteID)
	return err == nil && n.Project == g.Project
}

type libraryItem struct {
	ID      string       `json:"id"`
	Title   string       `json:"title"`
	Kind    string       `json:"kind"`
	Project string       `json:"project,omitempty"`
	Updated string       `json:"updated,omitempty"`
	Status  goals.Status `json:"status,omitempty"`
}

func noteItem(n notebook.Note) libraryItem {
	return libraryItem{ID: n.ID, Title: n.Title, Kind: "note", Project: n.Project, Updated: n.Updated.Format(time.RFC3339)}
}

type lookup struct {
	ID     string `json:"id"`
	Query  string `json:"query"`
	Offset int    `json:"offset"`
}

func (in lookup) matches(fields ...string) bool {
	q := strings.ToLower(strings.TrimSpace(in.Query))
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

func page[T any](items []T, offset, limit int) ([]T, int, error) {
	if offset < 0 || offset > len(items) {
		return nil, 0, errors.New("invalid offset")
	}
	end := min(offset+limit, len(items))
	next := 0
	if end < len(items) {
		next = end
	}
	return items[offset:end], next, nil
}

func libraryResult(item libraryItem, rows []libraryItem, body string, next int) (string, error) {
	data, err := json.Marshal(struct {
		Item  libraryItem   `json:"item,omitzero"`
		Items []libraryItem `json:"items,omitempty"`
		Body  string        `json:"body,omitempty"`
		Next  int           `json:"next_offset,omitempty"`
	}{Item: item, Items: rows, Body: body, Next: next})
	return string(data), err
}

var errLibrary = errors.New("library item unavailable")

// Never infer grants from a project name or return raw store records. Access
// is checked again on each call, even for IDs supplied by earlier searches.
func (e *Engine) libraryLookup(tool string, in lookup) (string, error) {
	if tool == "notebook_read" {
		n, err := e.chatNote(in.ID)
		if err != nil {
			return "", errLibrary
		}
		chunk, next, err := page([]rune(n.Body), in.Offset, 3000)
		if err != nil {
			return "", err
		}
		return libraryResult(noteItem(n), nil, string(chunk), next)
	}
	all, err := e.Notebook.List()
	if err != nil {
		return "", errLibrary
	}
	notes := all[:0]
	rows := []libraryItem{}
	for _, n := range all {
		if n.Archived || n.Access != "general" {
			continue
		}
		notes = append(notes, n)
		if tool == "notebook_search" && in.matches(n.Title, n.Project, n.Body) {
			rows = append(rows, noteItem(n))
		}
	}
	var item libraryItem
	if tool != "notebook_search" {
		var gs []goals.Goal
		for _, g := range e.Goals.List() {
			if e.chatGoalVisible(MainSession, g) {
				gs = append(gs, g)
			}
		}
		list, err := e.projectList(notes, gs, false)
		if err != nil {
			return "", errLibrary
		}
		for _, p := range list {
			entry := libraryItem{Kind: "project", ID: p.ID, Title: p.Title, Project: p.Name}
			if tool == "project_search" && in.matches(p.Title, p.Name) {
				rows = append(rows, entry)
			}
			if tool == "project_read" && p.ID == in.ID {
				item = entry
			}
		}
		if tool == "project_read" {
			if item.ID == "" {
				return "", errLibrary
			}
			for _, n := range notes {
				if n.Project == item.Project {
					rows = append(rows, noteItem(n))
				}
			}
			for _, g := range gs {
				if g.Project == item.Project {
					rows = append(rows, libraryItem{Kind: "goal", Title: oneLine(g.Title, 160), ID: g.ID, Status: g.Status})
				}
			}
		}
	}
	rows, next, err := page(rows, in.Offset, 8)
	if err != nil {
		return "", err
	}
	return libraryResult(item, rows, "", next)
}

func (e *Engine) libraryBindings() []luft.ToolBinding {
	var bindings []luft.ToolBinding
	for _, spec := range []struct{ name, desc string }{
		{"notebook_search", "Search active shared notes by title, body or project key, newest first. Omit query to browse."},
		{"notebook_read", "Read a shared note by ID. Offset counts characters."},
		{"project_search", "Find projects with visible members by title or key. Omit query to browse."},
		{"project_read", "List visible notes and goals in a project by ID. Use notebook_read for decisions and tasks."},
	} {
		field := luft.String("query", "Case-insensitive substring")
		if strings.HasSuffix(spec.name, "_read") {
			field = luft.String("id", "ID from search", luft.Required())
		}
		t, fn := luft.NewTypedTool(spec.name, spec.desc, luft.Object(field, luft.Integer("offset", "Use next_offset from a previous result to continue.")), func(_ context.Context, in lookup) (string, error) { return e.libraryLookup(spec.name, in) })
		bindings = append(bindings, luft.ToolBinding{Tool: t, Func: fn, Meta: luft.ToolMetadata{Source: "library", ReadOnly: true}})
	}
	return bindings
}

// Keep the tool call/result pairing for the transcript, but require a fresh
// permission check before giving a later turn any raw library data.
func storedExchange(request luft.Message, results []luft.ToolResult) (luft.Message, luft.Message) {
	request.Content = slices.Clone(request.Content)
	saved := luft.NewToolResultMessage(results)
	for index, call := range request.Content {
		switch call.Name {
		case "notebook_propose", "suggest_save":
			// The model's draft may contain an old passage or differ from what
			// the user saved. Keep the receipt and fetch the note afresh.
			request.Content[index].Input = json.RawMessage("{}")
		case "conversation_search", "notebook_search", "notebook_read", "project_search", "project_read", "briefing_read", "goal_read":
			request.Content[index].Input = json.RawMessage("{}")
			for i, b := range saved.Content {
				if b.Type == luft.TypeToolResult && b.ToolUseID == call.ID {
					saved.Content[i].Content = "Library result omitted. Repeat the lookup for current access."
				}
			}
		}
	}
	return request, saved
}
