package approvals

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Status represents an approval item's lifecycle.
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusDenied   Status = "denied"
	StatusCanceled Status = "canceled"
)

// Item is a human-in-the-loop approval request surfaced to clients.
type Item struct {
	ID         string `json:"id"`
	Tool       string `json:"tool"`
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	SessionID  string `json:"session_id,omitempty"`
	Status     Status `json:"status"`
	CreatedAt  string `json:"created_at"`
	ResolvedAt string `json:"resolved_at,omitempty"`
}

// ErrNotFound is returned when resolving an unknown approval ID.
var ErrNotFound = errors.New("approval request not found")

type pendingEntry struct {
	item Item
	ch   chan bool
}

// Broker pauses tool goroutines via Request until a user resolves them via Resolve.
type Broker struct {
	mu       sync.Mutex
	pending  map[string]*pendingEntry
	history  []Item
	onChange func(Item)
}

// NewBroker constructs a Broker with an optional change callback for broadcasting events.
func NewBroker(onChange func(Item)) *Broker {
	return &Broker{
		pending:  make(map[string]*pendingEntry),
		onChange: onChange,
	}
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "apr_" + hex.EncodeToString(b[:])
}

// Request registers an approval request, emits an event, and blocks until resolved or ctx cancels.
func (b *Broker) Request(ctx context.Context, sessionID, tool, title string, input json.RawMessage) (bool, error) {
	// Show the user the full input they are approving; cap only pathological sizes.
	detail := string(input)
	if len(detail) > 64*1024 {
		detail = detail[:64*1024] + "\n...(truncated)"
	}
	item := Item{
		ID:        newID(),
		Tool:      tool,
		Title:     title,
		Detail:    detail,
		SessionID: sessionID,
		Status:    StatusPending,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	entry := &pendingEntry{
		item: item,
		ch:   make(chan bool, 1),
	}

	b.mu.Lock()
	b.pending[item.ID] = entry
	cb := b.onChange
	b.mu.Unlock()

	if cb != nil {
		cb(item)
	}

	select {
	case approved := <-entry.ch:
		return approved, nil
	case <-ctx.Done():
		b.mu.Lock()
		if _, ok := b.pending[item.ID]; ok {
			delete(b.pending, item.ID)
			item.Status = StatusCanceled
			item.ResolvedAt = time.Now().UTC().Format(time.RFC3339)
			b.appendHistoryLocked(item)
		}
		cb := b.onChange
		b.mu.Unlock()
		if cb != nil {
			cb(item)
		}
		return false, ctx.Err()
	}
}

// Resolve completes a pending approval request and unblocks the waiting tool goroutine.
func (b *Broker) Resolve(id string, approved bool) (Item, error) {
	b.mu.Lock()
	entry, ok := b.pending[id]
	if !ok {
		b.mu.Unlock()
		return Item{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	delete(b.pending, id)
	item := entry.item
	if approved {
		item.Status = StatusApproved
	} else {
		item.Status = StatusDenied
	}
	item.ResolvedAt = time.Now().UTC().Format(time.RFC3339)
	b.appendHistoryLocked(item)
	cb := b.onChange
	b.mu.Unlock()

	entry.ch <- approved
	if cb != nil {
		cb(item)
	}
	return item, nil
}

// ListPending returns currently waiting approval requests, newest first.
func (b *Broker) ListPending() []Item {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Item, 0, len(b.pending))
	for _, e := range b.pending {
		out = append(out, e.item)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

// ListAll returns pending items followed by recent resolved items.
func (b *Broker) ListAll() []Item {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Item, 0, len(b.pending)+len(b.history))
	for _, e := range b.pending {
		out = append(out, e.item)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	for i := len(b.history) - 1; i >= 0; i-- {
		out = append(out, b.history[i])
	}
	return out
}

func (b *Broker) appendHistoryLocked(item Item) {
	b.history = append(b.history, item)
	if len(b.history) > 50 {
		b.history = b.history[len(b.history)-50:]
	}
}
