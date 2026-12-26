package chats

import (
	"context"
	"database/sql"
	"errors"
)

// A receipt is inserted in the same transaction as the user message. A lost
// HTTP response or process restart must never cause a second model turn.
var ErrDelivery = errors.New("this send was already resolved")

func (s *Store) Delivery(ctx context.Context, id, session string, settle bool) (string, error) {
	var status string
	if settle {
		// Race safely with a late POST. If the message isn't committed, seal its
		// ID before telling the client it can put the text back in the composer.
		if _, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO deliveries VALUES (?,?,'unsent')", id, session); err != nil {
			return "", err
		}
	}
	err := s.db.QueryRowContext(ctx, "SELECT status FROM deliveries WHERE id=? AND session=?", id, session).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return status, err
}

func (s *Store) FinishDelivery(ctx context.Context, id string, failed bool) error {
	status := "complete"
	if failed {
		status = "interrupted"
	}
	_, err := s.db.ExecContext(ctx, "UPDATE deliveries SET status=? WHERE id=? AND status='accepted'", status, id)
	return err
}
