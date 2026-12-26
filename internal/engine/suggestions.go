package engine

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

type Suggestion = chats.Suggestion

func fingerprint(s Suggestion) string {
	return briefing.Key(s.Kind, s.NoteID, strings.ToLower(strings.Join(strings.Fields(s.Text), " ")))
}

func (e *Engine) suggestionBinding(session string) luft.ToolBinding {
	t, fn := luft.NewTypedTool("suggest_save",
		"Offer to keep a reusable decision or synthesis as a note, shown under your reply. This does not save anything. Use notebook_save instead when the user asks to save, and remember for facts about the user.",
		luft.Object(
			luft.String("text", "A concise Markdown note in the user's language", luft.Required()),
			luft.String("title", "Title for a new note"),
			luft.String("project", "Optional project for a new note"),
			luft.String("note_id", "Append to this existing shared note instead of creating a duplicate"),
		), func(ctx context.Context, in Suggestion) (string, error) {
			s := Suggestion{Kind: "note", Text: strings.TrimSpace(in.Text)}
			if s.Text == "" || len(s.Text) > 3000 {
				return "", errors.New("suggest a concise statement")
			}
			if in.NoteID != "" {
				n, err := e.scopedNote(session, in.NoteID)
				if err != nil {
					return "", err
				}
				if containsSuggestion(n.Body, s.Text) {
					return "Already in this note. No suggestion needed.", nil
				}
				s.NoteID, s.Revision, s.Title, s.Project = n.ID, n.Revision, n.Title, n.Project
			} else {
				s.Title, s.Project = strings.TrimSpace(in.Title), e.scope(session)
				if s.Title == "" || len(s.Title) > 240 || len(s.Project) > 120 || strings.ContainsAny(s.Title+s.Project, "\r\n") {
					return "", errors.New("use a short note title and optional project")
				}
			}
			if err := e.offer(ctx, session, s); err != nil {
				return "", err
			}
			return "Optional suggestion prepared. Nothing saved. Finish your reply without repeating the suggestion or asking for approval.", nil
		})
	return luft.ToolBinding{Tool: t, Func: fn, Meta: luft.ToolMetadata{Source: "notebook"}}
}

func containsSuggestion(body, text string) bool {
	return strings.Contains(strings.ToLower(body), strings.ToLower(text))
}

func (e *Engine) suggestionCurrent(s Suggestion) bool {
	if s.Kind == "memory" {
		return !e.Memory.Known(s.Text) && (s.Replaces == "" || e.Memory.Known(s.Replaces))
	}
	if s.NoteID == "" {
		return true
	}
	n, err := e.chatNote(s.NoteID)
	return err == nil && n.Revision == s.Revision
}

// Only the authenticated UI can accept a suggestion. Its destination and
// expected note revision are taken from the saved turn, never from the form.
func (e *Engine) ResolveSuggestion(ctx context.Context, session, id, text string, save bool) error {
	if id == "" {
		return ErrSession
	}
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	c, err := e.chat(ctx, session)
	if err != nil {
		return err
	}
	path, err := e.Chats.Messages(ctx, c.Head)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(path, func(m chats.Message) bool { return m.Suggestion != nil && m.Suggestion.ID == id })
	if at < 0 {
		return ErrSession
	}
	m, s := path[at], *path[at].Suggestion
	text = strings.TrimSpace(text)
	if save && (text == "" || len(text) > 8192) {
		return errors.New("enter a short suggestion")
	}
	if save && !e.suggestionCurrent(s) {
		return notebook.ErrConflict
	}
	// Take the card down first, so a second click cannot save twice.
	m.Suggestion = nil
	if err := e.Chats.SetDetails(ctx, m.ID, m.Details); err != nil {
		return err
	}
	if save {
		if s.NoteID == "" {
			s.Project = c.Folder
		}
		if err := e.acceptSuggestion(s, text, m.ID); err != nil {
			m.Suggestion = &s
			return errors.Join(err, e.Chats.SetDetails(context.WithoutCancel(ctx), m.ID, m.Details))
		}
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: c.ID})
	return nil
}

func (e *Engine) acceptSuggestion(s Suggestion, text, source string) error {
	if s.Kind == "memory" {
		_, err := e.Memory.Remember(text, s.Replaces)
		return err
	}
	if s.Kind != "note" {
		return ErrSession
	}
	var n notebook.Note
	if s.NoteID != "" {
		var err error
		if n, err = e.chatNote(s.NoteID); err != nil {
			return err
		}
		if n.Revision != s.Revision {
			return notebook.ErrConflict
		}
		if n.Body != "" && !strings.HasSuffix(n.Body, "\n") {
			n.Body += "\n"
		}
	} else {
		n.Metadata = notebook.Metadata{Title: s.Title, Project: s.Project, Access: "general", Origin: "assistant", SourceChat: source}
	}
	n.Body += text
	if _, err := e.Notebook.Save(n); err != nil {
		return err
	}
	e.NotesChanged()
	return nil
}
