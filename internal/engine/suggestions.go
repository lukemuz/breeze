package engine

import (
	"context"
	"errors"
	"strings"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

type Suggestion struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title,omitempty"`
	Project  string `json:"project,omitempty"`
	NoteID   string `json:"note_id,omitempty"`
	Replaces string `json:"replaces,omitempty"`
	Revision string `json:"revision,omitempty"`
	Text     string `json:"text"`
}

func (s Suggestion) fingerprint() string {
	return briefing.Key(s.Kind, s.NoteID, strings.ToLower(strings.Join(strings.Fields(s.Text), " ")))
}

func (e *Engine) suggestionBinding(session string) luft.ToolBinding {
	t, fn := luft.NewTypedTool("suggest_save",
		"Offer to keep a reusable decision or synthesis as a note, shown under your reply. This does not save anything. Use notebook_propose instead when the user asks to save, and remember for facts about the user.",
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
				n, err := e.chatNote(in.NoteID)
				if err != nil {
					return "", err
				}
				if containsSuggestion(n.Body, s.Text) {
					return "Already in this note. No suggestion needed.", nil
				}
				s.NoteID, s.Revision, s.Title, s.Project = n.ID, n.Revision, n.Title, n.Project
			} else {
				s.Title, s.Project = strings.TrimSpace(in.Title), strings.TrimSpace(in.Project)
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

func sourceRef(sess *luft.Session) string {
	rows := conversationText(sess)
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Role == luft.RoleUser {
			return conversationRef(rows[0], rows[i])
		}
	}
	return ""
}

// Only the authenticated UI can accept a suggestion. Its destination and
// expected note revision are taken from the saved turn, never from the form.
func (e *Engine) ResolveSuggestion(ctx context.Context, session, id, text string, save bool) error {
	if session == "" || !isGeneralChat(session) || id == "" {
		return ErrSession
	}
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	sess, err := e.Sessions.Get(ctx, session)
	if err != nil {
		return ErrSession
	}
	suggestions, _ := luft.GetState[map[string]Suggestion](sess, "suggestions")
	for anchor, s := range suggestions {
		if s.ID != id {
			continue
		}
		text = strings.TrimSpace(text)
		if save && (text == "" || len(text) > 8192) {
			return errors.New("enter a short suggestion")
		}
		if save && !e.suggestionCurrent(s) {
			return notebook.ErrConflict
		}
		delete(suggestions, anchor)
		_ = luft.SetState(sess, "suggestions", suggestions)
		if err := luft.Save(ctx, e.Sessions, sess); err != nil {
			return err
		}
		if save {
			switch s.Kind {
			case "memory":
				_, err = e.Memory.Remember(text, s.Replaces)
			case "note":
				var n notebook.Note
				if s.NoteID != "" {
					n, err = e.chatNote(s.NoteID)
					if err == nil && n.Revision != s.Revision {
						err = notebook.ErrConflict
					}
					if n.Body != "" && !strings.HasSuffix(n.Body, "\n") {
						n.Body += "\n"
					}
				} else {
					n.Metadata = notebook.Metadata{Title: s.Title, Project: s.Project, Access: "general", Origin: "assistant"}
					rows := conversationText(sess)
					for _, row := range rows {
						if row.ID == anchor {
							n.SourceChat = conversationRef(rows[0], row)
							break
						}
					}
				}
				if err == nil {
					n.Body += text
					_, err = e.Notebook.Save(n)
					if err == nil {
						e.NotesChanged()
					}
				}
			default:
				err = ErrSession
			}
			if err != nil {
				suggestions[anchor] = s
				_ = luft.SetState(sess, "suggestions", suggestions)
				return errors.Join(err, luft.Save(context.Background(), e.Sessions, sess))
			}
		}
		e.publish(WireEvent{Type: "state_changed", SessionID: session})
		return nil
	}
	return ErrSession
}
