package engine

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

// Breeze saves notes and artifacts right away, because the user can see and
// undo each change in the chat. It asks first only when something cannot be
// undone, or when text from outside would reach every chat.

// saveTool saves notes. Chats from older versions used oldSaveTool, which
// always asked first.
const (
	saveTool    = "notebook_save"
	oldSaveTool = "notebook_propose"
)

// maxSaves is how many changes one reply may make.
const maxSaves = 10

var errUndone = errors.New("this is already undone")

// noteEdit cannot select an access level or move an existing note.
type noteEdit struct {
	ID      string `json:"id,omitempty"`
	Title   string `json:"title"`
	Project string `json:"project,omitempty"`
	Before  string `json:"before,omitempty"`
	Text    string `json:"text"`
}

func (e *Engine) noteSaveBinding(sessionID string) luft.ToolBinding {
	t, fn := luft.NewTypedTool(saveTool,
		"Save a note, or change one. Create a note, append to one or replace an exact passage. Use Markdown checkboxes for tasks, e.g. - [ ] Call movers @2027-04-02. It is saved right away and the user sees it with an Undo button. Use it when the user asks to keep, list or change something, or when that is part of what this chat is for.",
		luft.Object(
			luft.String("id", "Existing shared note ID. Omit for a new note."),
			luft.String("title", "Title for a new shared note."),

			luft.String("before", "Exact unique text to replace in an existing note, including a task line to check off. Omit to append."),
			luft.String("text", "Markdown to save. Leave empty to remove the text in before.", luft.Required()),
		), func(ctx context.Context, in noteEdit) (string, error) {
			return e.saveNote(ctx, sessionID, in)
		})
	return luft.ToolBinding{Tool: t, Func: fn, Meta: luft.ToolMetadata{Source: "notebook", Filesystem: true}}
}

func (e *Engine) chatNote(id string) (notebook.Note, error) {
	n, err := e.Notebook.Get(id)
	if err != nil || !n.InChat() {
		return notebook.Note{}, errLibrary
	}
	return n, nil
}

func (e *Engine) saveNote(ctx context.Context, sessionID string, in noteEdit) (string, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Project = e.scope(sessionID)
	action := "Created"
	n := notebook.Note{Metadata: notebook.Metadata{Title: in.Title, Project: in.Project, Access: "general", Origin: "assistant"}}
	if in.ID != "" {
		current, err := e.scopedNote(sessionID, in.ID)
		if err != nil {
			return "", err
		}
		n = current
		in.Title, in.Project = n.Title, n.Project
		action = "Added to"
		if in.Before != "" {
			if strings.TrimSpace(in.Before) == "" || strings.Count(n.Body, in.Before) != 1 {
				return "", errors.New("read the note and choose one unique passage to replace")
			}
			action = "Changed"
		}
	} else if in.Before != "" || in.Title == "" || len(in.Title) > 240 || len(in.Project) > 120 || strings.ContainsAny(in.Title+in.Project, "\r\n") {
		return "", errors.New("provide a short title and optional project key for a new note")
	}
	if in.Before == "" && strings.TrimSpace(in.Text) == "" {
		return "", errors.New("enter note text")
	}
	edited := false
	if n.Access == "always" && e.readOutside(sessionID) {
		text, changed, err := e.approveNote(ctx, sessionID, in)
		if err != nil {
			return "", err
		}
		in.Text, edited = text, changed
	}
	if in.Before != "" && in.Text == "" && !strings.HasSuffix(in.Before, "\n") {
		// Removing a whole line should not leave an empty one.
		at := strings.Index(n.Body, in.Before)
		if (at == 0 || n.Body[at-1] == '\n') && strings.HasPrefix(n.Body[at+len(in.Before):], "\n") {
			in.Before += "\n"
		}
	}
	before := n.Revision
	switch {
	case n.ID == "":
		n.Body = in.Text
		n.SourceChat = e.askedIn(ctx, sessionID)
	case in.Before != "":
		n.Body = strings.Replace(n.Body, in.Before, in.Text, 1)
	default:
		if n.Body != "" && !strings.HasSuffix(n.Body, "\n") {
			n.Body += "\n"
		}
		n.Body += in.Text
	}
	if err := e.claimSave(ctx, sessionID); err != nil {
		return "", err
	}
	// Save compares the revision of the entire file, including access and
	// archived metadata. Any change in the meantime stops this one.
	n.Editor = "Breeze"
	saved, err := e.Notebook.Save(n)
	if err != nil {
		return "", err
	}
	if t := e.turn(sessionID); t != nil {
		t.revisionMu.Lock()
		t.revisions[saved.ID] = saved.Revision
		t.revisionMu.Unlock()
	}
	if saved.Revision != before {
		e.saved(sessionID, chats.Saved{Kind: "note", Action: action, Target: saved.ID, Title: saved.Title, Before: before, After: saved.Revision, Old: in.Before, New: in.Text})
	}
	e.NotesChanged()
	return fmt.Sprintf("Saved note %s %q in project %q. User edited the text first: %t. Read again for current contents.", saved.ID, saved.Title, saved.Project, edited), nil
}

// approveNote asks before a note that every chat reads takes in anything from
// a reply that used outside sources.
func (e *Engine) approveNote(ctx context.Context, session string, in noteEdit) (string, bool, error) {
	preview := func(text string) (string, error) {
		if in.Before == "" && strings.TrimSpace(text) == "" {
			return "", errors.New("enter note text")
		}
		edit := in
		edit.Text = text
		raw, err := json.Marshal(edit)
		return string(raw), err
	}
	detail, err := preview(in.Text)
	if err != nil {
		return "", false, err
	}
	item, err := e.Approvals.Review(ctx, session, saveTool, "Change “"+in.Title+"”? Every chat reads this note", json.RawMessage(detail), "note", preview)
	if err != nil {
		return "", false, err
	}
	if item.Status != approvals.StatusApproved {
		return "", false, errors.New("user declined this note change. Do not repeat it")
	}
	var approved noteEdit
	err = json.Unmarshal([]byte(item.Detail), &approved)
	return approved.Text, item.Edited, err
}

func (e *Engine) readOutside(session string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	turn := e.turns[session]
	return turn == nil || turn.outside
}

// claim marks a turn as having done something, so it is kept and shown even
// if it is stopped later.
func (e *Engine) claim(ctx context.Context, session string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if turn := e.turns[session]; turn != nil {
		turn.acted = true
	}
	return nil
}

func (e *Engine) claimSave(ctx context.Context, session string) error {
	e.mu.Lock()
	turn := e.turns[session]
	full := turn != nil && len(turn.saves) >= maxSaves
	e.mu.Unlock()
	if turn == nil {
		return ErrSession
	}
	if full {
		return errors.New("enough changes for one reply. Tell the user what is left and offer to continue")
	}
	return e.claim(ctx, session)
}

// saved records a change for the user to see and undo under the reply.
func (e *Engine) saved(session string, s chats.Saved) {
	s.ID = rand.Text()
	e.mu.Lock()
	defer e.mu.Unlock()
	if turn := e.turns[session]; turn != nil {
		turn.saves = append(turn.saves, s)
	}
}

// changeArtifact saves an artifact and keeps what was there before.
func (e *Engine) changeArtifact(ctx context.Context, session, slug, surface string, change func() (artifacts.Meta, error)) (artifacts.Meta, error) {
	if err := e.claimSave(ctx, session); err != nil {
		return artifacts.Meta{}, err
	}
	before, err := e.Artifacts.Checkpoint(slug)
	if err != nil {
		return artifacts.Meta{}, err
	}
	meta, err := change()
	if err != nil {
		return meta, err
	}
	after, err := e.Artifacts.Revision(slug, surface)
	if err != nil {
		return meta, err
	}
	action := "Changed"
	if before == "" {
		action = "Created"
	}
	e.saved(session, chats.Saved{Kind: "artifact", Action: action, Target: slug, Title: meta.Title, Surface: surface, Before: before, After: after})
	event := WireEvent{Type: "artifact_updated", SessionID: session, Text: meta.Title, Detail: slug}
	e.mu.Lock()
	if turn := e.turns[session]; turn != nil && turn.wake {
		// Nobody asked just now, so it should not open by itself.
		event.SessionID = ""
	}
	e.mu.Unlock()
	e.publish(event)
	return meta, nil
}

// UndoSave reverses one change that Breeze made in a chat.
func (e *Engine) UndoSave(ctx context.Context, session, id string) error {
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
	for _, m := range path {
		i := slices.IndexFunc(m.Saved, func(s chats.Saved) bool { return s.ID == id })
		if i < 0 {
			continue
		}
		s := m.Saved[i]
		switch {
		case s.Undone:
			return errUndone
		case s.Kind == "file":
			if err := e.undoFile(c.ID, cmp.Or(s.Folder, c.Folder), s); err != nil {
				return err
			}
		case s.Kind == "checkpoint":
			if err := e.undoCheckpoint(ctx, c.ID, cmp.Or(s.Folder, c.Folder), s); err != nil {
				return err
			}
		case s.Kind != "note":
			if err := e.Artifacts.Revert(s.Target, s.Surface, s.Before, s.After); err != nil {
				return err
			}
			e.publish(WireEvent{Type: "artifact_updated", Text: s.Title, Detail: s.Target})
		default:
			if err := e.undoNote(s); err != nil {
				return err
			}
			e.NotesChanged()
		}
		m.Saved = slices.Clone(m.Saved)
		m.Saved[i].Undone = true
		if err := e.Chats.SetDetails(ctx, m.ID, m.Details); err != nil {
			return err
		}
		e.publish(WireEvent{Type: "state_changed", SessionID: c.ID})
		return nil
	}
	return ErrSession
}

// undoNote takes back one change and keeps any later ones.
func (e *Engine) undoNote(s chats.Saved) error {
	n, err := e.Notebook.Get(s.Target)
	if err != nil {
		return err
	}
	switch {
	case s.Before == "":
		if n.Archived {
			return errUndone
		}
		// The archive keeps the text, including anything added since.
		n.Archived, n.Access = true, "private"
	case n.Revision == s.After:
		old, err := e.Notebook.Earlier(s.Target, s.Before)
		if err != nil {
			return err
		}
		n.Body = old.Body
		n.Editor = old.Editor
	case s.New != "" && strings.Count(n.Body, s.New) == 1:
		n.Body = strings.Replace(n.Body, s.New, s.Old, 1)
	default:
		return errors.New("this note changed since. Open it to see its earlier versions")
	}
	_, err = e.Notebook.Save(n)
	return err
}

// undoneNotice keeps the model from relying on or repeating what the user
// took back.
func undoneNotice(path []chats.Message) string {
	var list []string
	for _, m := range path {
		for _, s := range m.Saved {
			if s.Undone {
				list = append(list, fmt.Sprintf("- %s %s %q", s.Action, s.Kind, s.Title))
			}
		}
	}
	if len(list) == 0 {
		return ""
	}
	return "\nThe user undid these changes you made in this chat. They no longer apply. Do not make them again unless asked:\n" + strings.Join(list[max(0, len(list)-20):], "\n") + "\n"
}

// askedIn returns the user's latest message in a chat, for linking a saved
// note back to it.
func (e *Engine) askedIn(ctx context.Context, session string) string {
	c, err := e.chat(ctx, session)
	if err != nil {
		return ""
	}
	path, _ := e.Chats.Messages(ctx, c.Head)
	for _, m := range slices.Backward(path) {
		if m.Role == luft.RoleUser && m.Text != "" {
			return m.ID
		}
	}
	return ""
}
