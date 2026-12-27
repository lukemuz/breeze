package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/luft"
)

// MainSession is the chat used when a caller names none. Other chats have
// IDs that start with chat-. They all work the same way.
const MainSession = "main"

var ErrSession = chats.ErrNotFound

// Thread describes one chat in the list.
type Thread struct {
	Head   string `json:"head"`
	Folder string `json:"folder,omitempty"`
	// Place is the linked folder it picked up, if it works in another than its
	// own.
	Place     string `json:"place,omitempty"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	Preview   string `json:"preview,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	Busy      bool   `json:"busy,omitempty"`
	// Empty chats have no messages or notes, so New chat can reuse them.
	Empty  bool `json:"empty,omitempty"`
	Unread bool `json:"unread,omitempty"`
	// Asking is set while something here waits for the user's approval.
	Asking bool `json:"asking,omitempty"`
	// Parent is the chat that started this one as a background task.
	Parent  string `json:"parent,omitempty"`
	Running bool   `json:"running,omitempty"`
	// Copy is set while the task works in a separate copy of the project.
	Copy   bool        `json:"copy,omitempty"`
	Follow *ChatFollow `json:"follow,omitempty"`
}

type Archive struct {
	Head      string    `json:"head"`
	ID        string    `json:"id"`
	Title     string    `json:"title,omitempty"`
	Preview   string    `json:"preview"`
	CreatedAt time.Time `json:"created_at"`
}

// describeMessage gives the chat store the text people see and a chat name.
func describeMessage(m luft.Message) (text, name string) {
	if isWake(m) {
		return "", ""
	}
	if m.Role != luft.RoleUser {
		return strings.TrimSpace(luft.TextContent(m)), ""
	}
	text, atts := splitUserMessage(m)
	switch {
	case text != "":
		name = oneLine(text, 64)
	case len(atts) > 0:
		name = oneLine(atts[0].Name, 64)
	}
	return text, name
}

// plainReport words a task's report the way a person would.
func plainReport(text string) string {
	text = strings.TrimPrefix(text, taskMark)
	rest, ok := strings.CutPrefix(text, jobReportMark)
	if !ok {
		return text
	}
	head, body, _ := strings.Cut(rest, "]")
	return head[:max(0, strings.LastIndex(head, ", "))] + ". " + strings.TrimSpace(body)
}

// chat loads one active chat. The main chat always exists.
func (e *Engine) chat(ctx context.Context, id string) (chats.Chat, error) {
	if id == "" {
		id = MainSession
	}
	c, err := e.Chats.Get(ctx, id)
	if errors.Is(err, ErrSession) && id == MainSession {
		c = chats.Chat{ID: id}
		err = e.Chats.Create(ctx, c)
	}
	if err == nil && !c.Archived.IsZero() {
		err = ErrSession
	}
	return c, err
}

// changeChat edits a chat's settings and tells open clients.
func (e *Engine) changeChat(ctx context.Context, id string, change func(*chats.Chat) error) error {
	c, err := e.chat(ctx, id)
	if err != nil {
		return err
	}
	if err := e.Chats.Update(ctx, c.ID, change); err != nil {
		return err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: c.ID})
	return nil
}

func (e *Engine) thread(c chats.Chat) Thread {
	t := Thread{
		ID: c.ID, Head: c.Head, Folder: c.Folder, Title: c.Name(), Preview: oneLine(plainReport(c.Preview), 90), Busy: e.SessionBusy(c.ID),
		Empty:  c.Head == "" && len(c.Notes) == 0,
		Unread: c.Unread, Follow: e.followView(c, false),
	}
	if t.Title == "" {
		t.Title = "New chat"
	}
	if c.Task != nil {
		t.Parent, t.Running, t.Copy = c.Task.Parent, c.Task.Running, c.Task.Copy != ""
	}
	if c.Place != "" && e.placeOf(c) == c.Place {
		t.Place = c.Place
	}
	if !c.Updated.IsZero() {
		t.UpdatedAt = c.Updated.Format(time.RFC3339Nano)
	}
	return t
}

// Threads returns the active chats, newest first.
func (e *Engine) Threads(ctx context.Context) []Thread {
	out := []Thread{}
	_, _ = e.chat(ctx, MainSession)
	list, _ := e.Chats.List(ctx, false)
	asking := e.asking()
	for _, c := range list {
		t := e.thread(c)
		t.Asking = asking[c.ID]
		out = append(out, t)
	}
	return out
}

// CreateThread starts an empty chat, optionally with notes attached.
func (e *Engine) CreateThread(ctx context.Context, title string, notes ...string) (Thread, error) {
	return e.CreateInFolder(ctx, "", title, notes...)
}

func (e *Engine) CreateInFolder(ctx context.Context, folder, title string, notes ...string) (Thread, error) {
	if err := e.checkFolder(folder); err != nil {
		return Thread{}, err
	}
	if len(notes) > maxChatNotes {
		return Thread{}, errLibrary
	}
	for _, id := range notes {
		if _, err := e.attachable(id); err != nil {
			return Thread{}, err
		}
	}
	c := chats.Chat{ID: chats.NewChatID(), Title: oneLine(title, 64), Updated: time.Now()}
	c.Folder, c.Auto = folder, e.folderAuto(folder)
	c.Notes = notes
	if err := e.Chats.Create(ctx, c); err != nil {
		return Thread{}, err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: c.ID})
	return e.thread(c), nil
}

// RenameThread sets a chat's title.
func (e *Engine) RenameThread(ctx context.Context, id, title string) error {
	title = oneLine(title, 80)
	if title == "" {
		return errors.New("enter a name")
	}
	return e.changeChat(ctx, id, func(c *chats.Chat) error {
		c.Title = title
		return nil
	})
}

// ArchiveThread moves a chat out of the list and ends what it does on its
// own. An empty one stays put.
func (e *Engine) ArchiveThread(ctx context.Context, id string) error {
	e.interrupt(cmp.Or(id, MainSession))
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	c, err := e.chat(ctx, id)
	if err != nil {
		return err
	}
	if e.SessionBusy(c.ID) {
		return ErrBusy
	}
	if c.Head == "" {
		return nil
	}
	if c.ID == MainSession {
		// Free the ID, so the next message starts a new main chat.
		c.ID = chats.NewChatID()
		err := e.Artifacts.RekeyChat(MainSession, c.ID)
		if err == nil {
			err = e.Chats.Rekey(ctx, MainSession, c.ID)
		}
		if err != nil {
			return errors.Join(err, e.Artifacts.RekeyChat(c.ID, MainSession))
		}
	}
	hadCopy := c.Task != nil && c.Task.Copy != ""
	err = e.changeChat(ctx, c.ID, func(c *chats.Chat) error {
		c.Archived, c.Follow, c.Unread = time.Now(), nil, false
		if c.Task != nil && c.Task.Copy != "" {
			t := *c.Task
			t.Copy, t.Ended = "", chats.CopyDiscarded
			c.Task = &t
		}
		return nil
	})
	if err == nil && hadCopy {
		e.removeCopy(ctx, c)
	}
	return err
}

// DeleteThread requires the exact branch shown in the confirmation, since
// another device may have replied or reused the default chat in the meantime.
func (e *Engine) DeleteThread(ctx context.Context, id, head string) error {
	if !e.interrupt(id) {
		return ErrBusy
	}
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	if e.turn(id) != nil {
		return ErrBusy
	}
	c, err := e.Chats.Get(ctx, id)
	if err != nil {
		return err
	}
	if head == "" || head != c.Head {
		return errors.New("this chat changed. Open it again before deleting")
	}
	if err := e.Artifacts.DetachChat(id, c.Folder); err != nil {
		return err
	}
	if err := e.Chats.Delete(ctx, id, id == MainSession); err != nil {
		return err
	}
	if c.Task != nil && c.Task.Copy != "" {
		e.removeCopy(ctx, c)
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: id})
	return nil
}

// RestoreThread puts an archived chat back in the list.
func (e *Engine) RestoreThread(ctx context.Context, id string) (Thread, error) {
	c, err := e.archived(ctx, id)
	if err != nil {
		return Thread{}, err
	}
	c.Archived = time.Time{}
	if err := e.Chats.Update(ctx, id, func(c *chats.Chat) error {
		c.Archived = time.Time{}
		return nil
	}); err != nil {
		return Thread{}, err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: id})
	return e.thread(c), nil
}

func (e *Engine) archived(ctx context.Context, id string) (chats.Chat, error) {
	c, err := e.Chats.Get(ctx, id)
	if err == nil && c.Archived.IsZero() {
		err = ErrSession
	}
	return c, err
}

// Archives lists archived chats whose text or title contains query.
func (e *Engine) Archives(ctx context.Context, query string) ([]Archive, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	found := map[string]string{}
	if query != "" {
		if err := e.Chats.Transcripts(ctx, func(c chats.Chat, lines []chats.Line) bool {
			for _, l := range lines {
				if strings.Contains(strings.ToLower(l.Text), query) {
					found[c.ID] = l.Text
					break
				}
			}
			return true
		}); err != nil {
			return nil, err
		}
	}
	list, err := e.Chats.List(ctx, true)
	if err != nil {
		return nil, err
	}
	out := []Archive{}
	for _, c := range list {
		preview := c.Preview
		if hit, ok := found[c.ID]; ok {
			preview = hit
		} else if query != "" && !strings.Contains(strings.ToLower(c.Name()), query) {
			continue
		}
		out = append(out, Archive{ID: c.ID, Head: c.Head, Title: c.Name(), Preview: oneLine(plainReport(preview), 150), CreatedAt: c.Archived})
	}
	return out, nil
}

func (e *Engine) ArchiveMessages(ctx context.Context, id string) ([]ChatMessage, error) {
	c, err := e.archived(ctx, id)
	if err != nil {
		return nil, err
	}
	path, err := e.Chats.DisplayMessages(ctx, c.Head)
	if err != nil {
		return nil, err
	}
	return e.flatten(path, nil), nil
}

// ShowVersion switches a chat to another version of an edited message or a
// retried reply.
func (e *Engine) ShowVersion(ctx context.Context, session, id string) error {
	e.interrupt(cmp.Or(session, MainSession))
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	c, err := e.chat(ctx, session)
	if err != nil {
		return err
	}
	if e.SessionBusy(c.ID) {
		return ErrBusy
	}
	if err := e.Chats.ShowVersion(ctx, c.ID, id); err != nil {
		return err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: c.ID})
	return nil
}

// appendToChat adds a message that is not part of a model turn.
func (e *Engine) appendToChat(ctx context.Context, session string, msg luft.Message) error {
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	c, err := e.Chats.Get(ctx, session)
	if err != nil {
		// Also makes the main chat. A report for an archived chat stays with it.
		if c, err = e.chat(ctx, session); err != nil {
			return err
		}
	}
	_, err = e.Chats.Append(ctx, c.ID, c.Head, c.Head, chats.Message{Message: msg})
	return err
}

const maxChatNotes = 10

// SetChatNotes chooses the notes a chat reads in full on every message.
func (e *Engine) SetChatNotes(ctx context.Context, session string, ids []string) error {
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) > maxChatNotes {
		return fmt.Errorf("attach at most %d notes to a chat", maxChatNotes)
	}
	return e.changeChat(ctx, session, func(c *chats.Chat) error {
		for _, id := range ids {
			// A note that became unavailable must not block removing another one.
			if _, err := e.attachable(id); err != nil && !slices.Contains(c.Notes, id) {
				return err
			}
		}
		c.Notes = ids
		return nil
	})
}
