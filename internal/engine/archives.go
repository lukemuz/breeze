package engine

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/lukemuz/luft"
)

var ErrSession = errors.New("conversation unavailable")

type Archive struct {
	ID        string    `json:"id"`
	Preview   string    `json:"preview"`
	CreatedAt time.Time `json:"created_at"`
	Legacy    bool      `json:"legacy,omitempty"`
}

func validChatID(id string) bool {
	// Keep existing named API conversations. Reserve the archive namespace
	// and prevent aliases of main or note sessions on case-insensitive disks.
	lower := strings.ToLower(id)
	if id == "" || strings.HasPrefix(lower, "archive-") {
		return false
	}
	if lower == MainSession || strings.HasPrefix(lower, "note-") {
		return lower == id
	}
	return true
}

func (e *Engine) sessionAllowed(id string) bool {
	if !validChatID(id) {
		return false
	}
	note, ok := strings.CutPrefix(id, "note-")
	if !ok {
		return true
	}
	_, err := e.chatNote(note)
	return err == nil
}

const archiveTime = "20060102-150405"

// Old archives had second-resolution timestamps and no source session.
// Surface them separately in Main Chat so the user can review before resuming.
func archiveInfo(s *luft.Session, session string) (Archive, bool) {
	suffix, ok := strings.CutPrefix(s.ID, "archive-")
	if !ok {
		return Archive{}, false
	}
	at, err := time.Parse(archiveTime, suffix)
	if err != nil {
		return Archive{}, false
	}
	source, err := luft.GetState[string](s, "source")
	legacy := len(suffix) == len(archiveTime) && s.State == nil
	if legacy {
		source = MainSession
	}
	if (!legacy && err != nil) || source != session {
		return Archive{}, false
	}
	return Archive{ID: s.ID, CreatedAt: at, Legacy: legacy}, true
}

func (e *Engine) Archives(ctx context.Context, session, query string) ([]Archive, error) {
	if session == "" {
		session = MainSession
	}
	if !e.sessionAllowed(session) {
		return nil, ErrSession
	}
	ids, err := e.Sessions.ListIDs(ctx, "archive-", 0)
	if err != nil {
		return nil, err
	}
	query = strings.ToLower(strings.TrimSpace(query))
	out := []Archive{}
	for i := len(ids) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s, err := e.Sessions.Get(ctx, ids[i])
		if err != nil || s.ID != ids[i] {
			continue
		}
		a, ok := archiveInfo(s, session)
		if !ok {
			continue
		}
		for _, msg := range s.History {
			body := strings.TrimSpace(luft.TextContent(msg))
			if body != "" && strings.Contains(strings.ToLower(body), query) {
				a.Preview = oneLine(body, 150)
				break
			}
		}
		if a.Preview != "" || query == "" {
			out = append(out, a)
		}
	}
	return out, nil
}

func (e *Engine) archive(ctx context.Context, session, id string) (*luft.Session, error) {
	if !strings.HasPrefix(id, "archive-") || !e.sessionAllowed(session) {
		return nil, ErrSession
	}
	s, err := e.Sessions.Get(ctx, id)
	if err != nil || s.ID != id {
		return nil, ErrSession
	}
	if _, ok := archiveInfo(s, session); !ok {
		return nil, ErrSession
	}
	return s, nil
}

func (e *Engine) ArchiveMessages(ctx context.Context, session, id string) ([]ChatMessage, error) {
	if session == "" {
		session = MainSession
	}
	s, err := e.archive(ctx, session, id)
	if err != nil {
		return nil, err
	}
	return e.flatten(s), nil
}

func (e *Engine) ClearSession(ctx context.Context, session string) error {
	return e.replaceSession(ctx, session, "")
}

func (e *Engine) ResumeArchive(ctx context.Context, session, id string) error {
	if id == "" {
		return ErrSession
	}
	return e.replaceSession(ctx, session, id)
}

// Archive the displaced conversation before changing the active copy. A new
// turn can reserve a slot but cannot load the session during this swap.
func (e *Engine) replaceSession(ctx context.Context, session, id string) error {
	if session == "" {
		session = MainSession
	}
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	if e.SessionBusy(session) {
		return ErrBusy
	}
	if !e.sessionAllowed(session) {
		return ErrSession
	}
	next := &luft.Session{ID: session}
	if id != "" {
		archived, err := e.archive(ctx, session, id)
		if err != nil {
			return err
		}
		next.History = archived.History
	}
	cur, err := luft.Load(ctx, e.Sessions, session)
	if err != nil {
		return err
	}
	if len(cur.History) > 0 {
		saved := &luft.Session{ID: "archive-" + time.Now().UTC().Format(archiveTime+".000000000"), History: cur.History}
		if err := luft.SetState(saved, "source", session); err != nil {
			return err
		}
		if err := e.Sessions.Create(ctx, saved); err != nil {
			return err
		}
	}
	if err := luft.Save(ctx, e.Sessions, next); err != nil {
		return err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: session})
	return nil
}
