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
		out = append(out, Thread{ID: MainSession, Title: "Main chat", Busy: e.SessionBusy(MainSession)})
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
func (e *Engine) CreateThread(ctx context.Context, title string) (Thread, error) {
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
	e.sessionMu.Lock()
	err := e.Sessions.Create(ctx, sess)
	e.sessionMu.Unlock()
	if err != nil {
		return Thread{}, err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: id})
	return e.summarizeThread(sess), nil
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
	if len(cur.History) > 0 {
		saved := &luft.Session{ID: "archive-" + time.Now().UTC().Format(archiveTime+".000000000")}
		copyConversation(saved, cur)
		if err := luft.SetState(saved, "source", MainSession); err != nil {
			return err
		}
		if err := e.Sessions.Create(ctx, saved); err != nil {
			return err
		}
	}
	if err := e.Sessions.Delete(ctx, id); err != nil {
		return err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: MainSession})
	return nil
}
