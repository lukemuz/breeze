package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

// A proposal cannot select an access level or move an existing note. The
// reviewer can edit the new Markdown. The destination and old text are fixed.
type noteProposal struct {
	ID      string `json:"id,omitempty"`
	Title   string `json:"title"`
	Project string `json:"project,omitempty"`
	Before  string `json:"before,omitempty"`
	Text    string `json:"text"`
}

func (e *Engine) noteProposalBinding(sessionID string) luft.ToolBinding {
	t, fn := luft.NewTypedTool("notebook_propose",
		"Offer an editable note change for the user's approval. Create a decision note, append project progress or replace an exact passage. Use Markdown checkboxes for tasks, e.g. - [ ] Call movers @2027-04-02. Only report a save after confirmation.",
		luft.Object(
			luft.String("id", "Existing shared note ID. Omit for a new note."),
			luft.String("title", "Title for a new shared note."),
			luft.String("project", "Original project key for a new note. A new key creates a project."),
			luft.String("before", "Exact unique text to replace in an existing note, including a task line to check off. Omit to append."),
			luft.String("text", "Proposed Markdown to save.", luft.Required()),
		), func(ctx context.Context, in noteProposal) (string, error) {
			return e.proposeNote(ctx, sessionID, in)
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

func (e *Engine) proposeNote(ctx context.Context, sessionID string, in noteProposal) (string, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Project = strings.TrimSpace(in.Project)
	op := "Create shared note"
	n := notebook.Note{Metadata: notebook.Metadata{Title: in.Title, Project: in.Project, Access: "general", Origin: "assistant"}}
	if in.ID != "" {
		current, err := e.chatNote(in.ID)
		if err != nil {
			return "", err
		}
		n = current
		in.Title, in.Project = n.Title, n.Project
		op = "Append to shared note"
		if in.Before != "" {
			if strings.TrimSpace(in.Before) == "" || strings.Count(n.Body, in.Before) != 1 {
				return "", errors.New("read the note and choose one unique passage to replace")
			}
			op = "Replace text in shared note"
		}
	} else if in.Before != "" || in.Title == "" || len(in.Title) > 240 || len(in.Project) > 120 || strings.ContainsAny(in.Title+in.Project, "\r\n") {
		return "", errors.New("provide a short title and optional project key for a new note")
	}
	preview := func(text string) (string, error) {
		if strings.TrimSpace(text) == "" {
			return "", errors.New("enter note text")
		}
		edit := in
		edit.Text = text
		raw, err := json.Marshal(edit)
		return string(raw), err
	}
	detail, err := preview(in.Text)
	if err != nil {
		return "", err
	}
	item, err := e.Approvals.Review(ctx, sessionID, "notebook_propose", op+" · "+n.Title, json.RawMessage(detail), "note", preview)
	if err != nil {
		return "", err
	}
	if item.Status != approvals.StatusApproved {
		return "", errors.New("user declined this note change. Do not repeat it")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var approved noteProposal
	if err := json.Unmarshal([]byte(item.Detail), &approved); err != nil {
		return "", err
	}
	switch {
	case n.ID == "":
		n.Body = approved.Text
		n.SourceChat = e.askedIn(ctx, sessionID)
	case in.Before != "":
		n.Body = strings.Replace(n.Body, in.Before, approved.Text, 1)
	default:
		if n.Body != "" && !strings.HasSuffix(n.Body, "\n") {
			n.Body += "\n"
		}
		n.Body += approved.Text
	}
	// Save compares the revision of the entire file, including access and
	// archived metadata. Any change during review invalidates this approval.
	saved, err := e.Notebook.Save(n)
	if err != nil {
		return "", err
	}
	e.NotesChanged()
	return fmt.Sprintf("Saved note %s %q in project %q. User edited proposal: %t. Read again for current contents.", saved.ID, saved.Title, saved.Project, item.Edited), nil
}

func hasNoteLink(input json.RawMessage) bool {
	var req struct {
		NoteID string `json:"note_id"`
	}
	return json.Unmarshal(input, &req) == nil && req.NoteID != ""
}

func (e *Engine) goalChatNote(id string) (notebook.Note, error) {
	n, err := e.chatNote(id)
	if err == nil && len(n.Body) > 32000 {
		return notebook.Note{}, errors.New("linked notes must be at most 32 KB")
	}
	return n, err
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
