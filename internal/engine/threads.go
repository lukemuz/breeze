package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/lukemuz/luft"
)

// Thread describes one active general chat conversation (main or chat-*).
type Thread struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Preview   string `json:"preview,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	Busy      bool   `json:"busy,omitempty"`
	// Empty chats have no messages or notes, so New chat can reuse them.
	Empty bool `json:"empty,omitempty"`
}

// isGeneralChat reports whether sessionID is a full-capability chat thread
// (main or chat-*), as opposed to a single-note session (note-*).
func isGeneralChat(sessionID string) bool {
	return sessionID == "" || sessionID == MainSession || strings.HasPrefix(sessionID, "chat-")
}

func threadTitleFromMessage(msg luft.Message) string {
	body, atts := splitUserMessage(msg)
	if body != "" {
		return oneLine(body, 64)
	}
	if len(atts) > 0 {
		return oneLine(atts[0].Name, 64)
	}
	return ""
}

func (e *Engine) summarizeThread(s *luft.Session) Thread {
	title, _ := luft.GetState[string](s, "title")
	updated, _ := luft.GetState[string](s, "updated_at")
	notes, _ := luft.GetState[[]string](s, "notes")
	var preview string
	for _, msg := range s.History {
		if title == "" && msg.Role == luft.RoleUser {
			title = threadTitleFromMessage(msg)
		}
		if msg.Role == luft.RoleUser {
			if body, _ := splitUserMessage(msg); body != "" {
				preview = oneLine(body, 90)
			}
		} else if txt := strings.TrimSpace(luft.TextContent(msg)); txt != "" {
			preview = oneLine(txt, 90)
		}
	}
	if title == "" {
		if s.ID == MainSession {
			title = "Main chat"
		} else {
			title = "New chat"
		}
	}
	return Thread{
		ID:        s.ID,
		Title:     title,
		Preview:   preview,
		UpdatedAt: updated,
		Busy:      e.SessionBusy(s.ID),
		Empty:     len(s.History) == 0 && len(notes) == 0,
	}
}

// Threads returns Main Chat plus any active chat-* threads, newest first.
func (e *Engine) Threads(ctx context.Context) []Thread {
	ids, _ := e.Sessions.ListIDs(ctx, "chat-", 0)
	seen := map[string]bool{MainSession: true}
	out := make([]Thread, 0, len(ids)+1)

	if mainSess, err := luft.Load(ctx, e.Sessions, MainSession); err == nil {
		out = append(out, e.summarizeThread(mainSess))
	} else {
		out = append(out, Thread{ID: MainSession, Title: "Main chat", Busy: e.SessionBusy(MainSession), Empty: true})
	}
	for _, id := range ids {
		if seen[id] || !strings.HasPrefix(id, "chat-") {
			continue
		}
		seen[id] = true
		s, err := e.Sessions.Get(ctx, id)
		if err != nil {
			continue
		}
		out = append(out, e.summarizeThread(s))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		if out[i].ID == MainSession {
			return true
		}
		if out[j].ID == MainSession {
			return false
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// CreateThread creates a fresh chat-* thread without clearing existing chats.
func (e *Engine) CreateThread(ctx context.Context, title string, notes ...string) (Thread, error) {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return Thread{}, err
	}
	id := "chat-" + hex.EncodeToString(raw[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	sess := &luft.Session{ID: id}
	if clean := oneLine(title, 64); clean != "" {
		_ = luft.SetState(sess, "title", clean)
	}
	_ = luft.SetState(sess, "updated_at", now)
	for _, id := range notes {
		if _, err := e.attachable(id); err != nil {
			return Thread{}, err
		}
	}
	if len(notes) > 0 {
		_ = luft.SetState(sess, "notes", notes)
	}
	e.sessionMu.Lock()
	err := e.Sessions.Create(ctx, sess)
	e.sessionMu.Unlock()
	if err != nil {
		return Thread{}, err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: id})
	return e.summarizeThread(sess), nil
}

// keepCopy saves a conversation to History. Extra chats share the main
// chat's History, so a copy outlives the chat it came from.
func (e *Engine) keepCopy(ctx context.Context, s *luft.Session) error {
	if len(s.History) == 0 {
		return nil
	}
	saved := &luft.Session{ID: "archive-" + time.Now().UTC().Format(archiveTime+".000000000")}
	copyConversation(saved, s)
	source := s.ID
	if isGeneralChat(source) {
		source = MainSession
	}
	if err := luft.SetState(saved, "source", source); err != nil {
		return err
	}
	return e.Sessions.Create(ctx, saved)
}

// RenameThread sets a chat's title.
func (e *Engine) RenameThread(ctx context.Context, id, title string) error {
	title = oneLine(title, 80)
	if title == "" {
		return errors.New("enter a name")
	}
	if !isGeneralChat(id) || !validChatID(id) {
		return ErrSession
	}
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	s, err := e.Sessions.Get(ctx, id)
	if err != nil {
		return ErrSession
	}
	_ = luft.SetState(s, "title", title)
	if err := luft.Save(ctx, e.Sessions, s); err != nil {
		return err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: id})
	return nil
}

// RestoreArchive moves an archived chat back into the chat list.
func (e *Engine) RestoreArchive(ctx context.Context, id string) (Thread, error) {
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	saved, err := e.archive(ctx, MainSession, id)
	if err != nil {
		return Thread{}, err
	}
	s := &luft.Session{ID: "chat-" + strings.ToLower(rand.Text())}
	copyConversation(s, saved)
	if err := e.Sessions.Create(ctx, s); err != nil {
		return Thread{}, err
	}
	if err := e.Sessions.Delete(ctx, id); err != nil {
		return Thread{}, err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: s.ID})
	return e.summarizeThread(s), nil
}

// DeleteThread archives a chat-* thread's messages (if non-empty) and removes it.
func (e *Engine) DeleteThread(ctx context.Context, id string) error {
	if !strings.HasPrefix(id, "chat-") {
		return errors.New("only extra chat threads can be deleted; use Clear chat on Main chat")
	}
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	if e.SessionBusy(id) {
		return ErrBusy
	}
	cur, err := e.Sessions.Get(ctx, id)
	if err != nil {
		return ErrSession
	}
	if err := e.keepCopy(ctx, cur); err != nil {
		return err
	}
	if err := e.Sessions.Delete(ctx, id); err != nil {
		return err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: MainSession})
	return nil
}

// moveNoteChats turns conversations that used to live inside a note into
// ordinary chats with that note attached. A note the user has since made
// private keeps its conversation hidden.
func (e *Engine) moveNoteChats(ctx context.Context) error {
	ids, err := e.Sessions.ListIDs(ctx, "note-", 0)
	if err != nil {
		return err
	}
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	for _, id := range ids {
		n, err := e.chatNote(strings.TrimPrefix(id, "note-"))
		if err != nil {
			continue
		}
		old, err := e.Sessions.Get(ctx, id)
		if err != nil || len(old.History) == 0 {
			continue
		}
		s := &luft.Session{ID: "chat-" + strings.ToLower(rand.Text())}
		copyConversation(s, old)
		_ = luft.SetState(s, "title", n.Title)
		_ = luft.SetState(s, "notes", []string{n.ID})
		if err := e.Sessions.Create(ctx, s); err != nil {
			return err
		}
		if err := e.Sessions.Delete(ctx, id); err != nil {
			return err
		}
	}
	return nil
}
