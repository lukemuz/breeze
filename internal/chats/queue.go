package chats

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/lukemuz/luft"
)

// Queued is a message sent while Breeze was still working. It joins the
// conversation as soon as the model can read it.
type Queued struct {
	ID string
	At time.Time
	QueuedMessage
}

type QueuedMessage struct {
	luft.Message
	// Tools and Artifact are used if the message starts a reply of its own.
	Tools    []string `json:"tools,omitempty"`
	Artifact string   `json:"artifact,omitempty"`
}

var ErrQueued = errors.New("this message was already read or taken back")

// Queue keeps a message until it is read. Its delivery is complete at once,
// because Breeze has it. Sending the same ID again changes nothing.
func (s *Store) Queue(ctx context.Context, chat, id string, m QueuedMessage) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(q queryer) error {
		res, err := q.ExecContext(ctx, "INSERT OR IGNORE INTO deliveries VALUES (?,?,'complete')", id, chat)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrDelivery
		}
		_, err = q.ExecContext(ctx, "INSERT INTO queue (id, chat, at, content) VALUES (?,?,?,?)", id, chat, time.Now().UTC().Format(time.RFC3339Nano), string(raw))
		return err
	})
}

// Waiting lists a chat's queued messages, oldest first.
func (s *Store) Waiting(ctx context.Context, chat string) ([]Queued, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, at, content FROM queue WHERE chat = ? ORDER BY seq", chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Queued
	for rows.Next() {
		var m Queued
		var at, raw string
		if err := rows.Scan(&m.ID, &at, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &m.QueuedMessage); err != nil {
			return nil, err
		}
		m.At, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, m)
	}
	return out, rows.Err()
}

// TakeBack removes a message that was not read yet.
func (s *Store) TakeBack(ctx context.Context, chat, id string) error {
	return s.tx(ctx, func(q queryer) error { return takeQueued(ctx, q, chat, id) })
}

func takeQueued(ctx context.Context, q queryer, chat, id string) error {
	res, err := q.ExecContext(ctx, "DELETE FROM queue WHERE id = ? AND chat = ?", id, chat)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrQueued
	}
	return nil
}
