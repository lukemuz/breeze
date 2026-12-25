package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/luft"
	"github.com/lukemuz/luft/stores"
)

// importSessions moves chats from the old one-file-per-chat format into the
// database once. The files stay beside it in sessions-imported as a backup.
func (e *Engine) importSessions(ctx context.Context) error {
	if done, err := e.Chats.Imported(ctx); done || err != nil {
		return err
	}
	dir := filepath.Join(e.DataDir, "sessions")
	var all []chats.Imported
	_, err := os.Stat(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil {
		old, err := stores.NewFileStore(dir)
		if err != nil {
			return err
		}
		ids, err := old.ListIDs(ctx, "", 0)
		if err != nil {
			return err
		}
		// An active chat keeps its message links when an archived copy has
		// the same messages.
		archived := func(id string) bool { return strings.HasPrefix(id, "archive-") }
		ids = append(slices.DeleteFunc(slices.Clone(ids), archived), slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !archived(id) })...)
		used := map[string]bool{}
		for _, id := range ids {
			s, err := old.Get(ctx, id)
			if err != nil || s.ID != id {
				log.Printf("breezed: a chat file could not be read. It stays in sessions-imported: %v", err)
				continue
			}
			if c, ok := e.importSession(s, used); ok {
				all = append(all, c)
			}
		}
	}
	if err := e.Chats.Import(ctx, all); err != nil {
		return err
	}
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	if err := os.Rename(dir, dir+"-imported"); err != nil {
		log.Printf("breezed: chats are imported, but the old folder could not be renamed: %v", err)
	}
	return nil
}

// importSession converts one old chat. Earlier answers and wordings become
// versions beside the message they were replaced by.
func (e *Engine) importSession(s *luft.Session, used map[string]bool) (chats.Imported, bool) {
	var out chats.Imported
	if len(s.History) == 0 {
		return out, false
	}
	type pastReply struct {
		Prompt string
		Body   string
		Model  *ModelChoice
	}
	title, _ := luft.GetState[string](s, "title")
	updated, _ := luft.GetState[string](s, "updated_at")
	legacy, _ := luft.GetState[string](s, "legacy_date")
	times, _ := luft.GetState[[]string](s, "message_times")
	models, _ := luft.GetState[map[string]ModelChoice](s, "models")
	past, _ := luft.GetState[map[string][]pastReply](s, "past_replies")
	offers, _ := luft.GetState[map[string]chats.Suggestion](s, "suggestions")
	saved, _ := luft.GetState[map[string][]memory.Change](s, "remembered")
	surfaces, _ := luft.GetState[map[string]string](s, "surfaces")
	short, _ := luft.GetState[struct {
		Through int
		Text    string
	}](s, "condensed")
	out.Model, _ = luft.GetState[ModelChoice](s, "model")
	out.Notes, _ = luft.GetState[[]string](s, "notes")
	out.Offered, _ = luft.GetState[[]string](s, "offered")
	out.Updated = parseTime(updated)

	// Work out what kind of chat this was.
	out.ID = s.ID
	source := s.ID
	if stamp, ok := strings.CutPrefix(s.ID, "archive-"); ok {
		at, err := time.Parse("20060102-150405", stamp)
		if err != nil {
			at = time.Now()
		}
		out.ID, out.Archived = chats.NewChatID(), at
		source, _ = luft.GetState[string](s, "source")
		if out.Updated.IsZero() {
			out.Updated = at
		}
	}
	if id, ok := strings.CutPrefix(source, "note-"); ok {
		n, err := e.chatNote(id)
		if err != nil {
			log.Printf("breezed: a chat about a note that is no longer shared stays in sessions-imported")
			return out, false
		}
		out.ID, out.Title, out.Notes = chats.NewChatID(), n.Title, []string{n.ID}
	} else if out.ID != MainSession && !strings.HasPrefix(out.ID, "chat-") {
		out.ID = chats.NewChatID()
	}

	// Links to messages were made from their content. Keep them working.
	var firstText, firstAt string
	parent := ""
	for i, m := range s.History {
		key := "msg-" + strconv.Itoa(i+1)
		msg := chats.Message{Message: m, Parent: parent}
		if i < len(times) {
			msg.At = parseTime(times[i])
		}
		text, name := describeMessage(m)
		if name != "" && out.Title == "" && title != "" && title != name {
			out.Title = title
		}
		if name != "" {
			title = "" // Only the first message can have named the chat.
		}
		if text != "" {
			at := ""
			if i < len(times) {
				at = times[i]
			}
			if firstText == "" {
				firstText, firstAt = text, at
			}
			msg.ID = briefing.Key("chat", firstText, firstAt, key, m.Role, text, at)
		}
		if msg.ID == "" || used[msg.ID] {
			msg.ID = chats.NewID()
		}
		used[msg.ID] = true
		if c, ok := models[key]; ok {
			msg.Model = &c
		}
		if offer, ok := offers[key]; ok {
			msg.Suggestion = &offer
		}
		msg.Remembered = saved[key]
		if i == 0 {
			msg.Surfaces = surfaces
		}
		if isUserTurn(m) {
			// Answers up to an edit belong to the wording it replaced.
			var group []chats.Message
			for _, p := range past[key] {
				group = append(group, chats.Message{
					ID: chats.NewID(), At: msg.At, Parent: msg.ID, Details: chats.Details{Model: p.Model},
					Message: luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{{Type: luft.TypeText, Text: p.Body}}},
				})
				if p.Prompt == "" {
					continue
				}
				before := chats.Message{ID: chats.NewID(), At: msg.At, Parent: parent, Message: editedMessage(m, p.Prompt)}
				out.Messages = append(out.Messages, before)
				for _, answer := range group {
					answer.Parent = before.ID
					out.Messages = append(out.Messages, answer)
				}
				group = nil
			}
			out.Messages = append(append(out.Messages, msg), group...)
		} else {
			out.Messages = append(out.Messages, msg)
		}
		if i+1 == short.Through && i+1 < len(s.History) {
			out.Condensed = chats.Condensed{Through: msg.ID, Text: short.Text}
		}
		parent = msg.ID
	}
	if title != "" {
		out.Title = title
	}
	out.Head = parent
	if out.Updated.IsZero() {
		out.Updated = parseTime(legacy)
	}
	return out, true
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// importGoals turns goals from the old separate Goals page into chats that
// continue on their own. The files stay in goals-imported as a backup.
func (e *Engine) importGoals(ctx context.Context) error {
	dir := filepath.Join(e.DataDir, "goals")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		// The ID makes this safe to repeat if it stops halfway.
		id := "chat-goal-" + strings.TrimPrefix(entry.Name(), "g_")
		if _, err := e.Chats.Get(ctx, id); err == nil {
			continue
		}
		var g struct {
			Title, Objective, Status string
			DoneWhen                 string    `json:"done_when"`
			DailyAt                  string    `json:"daily_at"`
			NoteID                   string    `json:"note_id"`
			Every                    string    `json:"min_interval"`
			NextRunAt                time.Time `json:"next_run_at"`
			LastSurfaced             string    `json:"last_surfaced"`
			LastSurfacedAt           time.Time `json:"last_surfaced_at"`
			CreatedAt                time.Time `json:"created_at"`
			MCP                      []string
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name(), "goal.json"))
		if err == nil {
			err = json.Unmarshal(raw, &g)
		}
		if err != nil || strings.TrimSpace(g.Objective) == "" {
			log.Printf("breezed: goal %s could not be read. It stays in goals-imported: %v", entry.Name(), err)
			continue
		}
		what := g.Objective
		if g.DoneWhen != "" {
			what += "\nDone when: " + g.DoneWhen
		}
		c := chats.Chat{ID: id, Title: oneLine(g.Title, 64), Updated: time.Now()}
		if g.Status != "done" {
			c.Follow = &chats.Follow{What: oneLine(what, 400), Since: g.CreatedAt, Next: g.NextRunAt, Again: g.DailyAt, Tools: append([]string{}, g.MCP...), Seen: time.Now().UTC(), Paused: g.Status == "paused" || g.Status == "failed"}
			if g.DailyAt == "" {
				c.Follow.Again = g.Every
			}
			if notes, err := os.ReadFile(filepath.Join(dir, entry.Name(), "notes.md")); err == nil && len(notes) > 0 {
				c.Follow.Log = []chats.Check{{At: time.Now().UTC(), Note: oneLine(string(notes[max(0, len(notes)-4000):]), 4000)}}
			}
		}
		if n, err := e.chatNote(g.NoteID); err == nil {
			c.Notes = []string{n.ID}
		}
		if err := e.Chats.Create(ctx, c); err != nil {
			return err
		}
		msgs := []chats.Message{{Message: luft.NewUserMessage(what), At: g.CreatedAt}}
		if g.LastSurfaced != "" {
			msgs = append(msgs, chats.Message{At: g.LastSurfacedAt, Message: luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{{Type: luft.TypeText, Text: g.LastSurfaced}}}})
		}
		if _, err := e.Chats.Append(ctx, id, "", "", msgs...); err != nil {
			return err
		}
	}
	return os.Rename(dir, dir+"-imported")
}
