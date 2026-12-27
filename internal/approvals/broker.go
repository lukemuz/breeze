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
	ID     string `json:"id"`
	Tool   string `json:"tool"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Editor string `json:"editor,omitempty"`
	Edited bool   `json:"edited,omitempty"`
	// CanAlways lets the user allow this tool for the rest of the chat. Always
	// is set once they did.
	CanAlways bool `json:"can_always,omitempty"`
	Always    bool `json:"always,omitempty"`
	// CanAuto offers to stop asking about work in this chat's folder. Auto is
	// set once the user took that. With Covered, the setting answers this too.
	CanAuto    bool   `json:"can_auto,omitempty"`
	Auto       bool   `json:"auto,omitempty"`
	Covered    bool   `json:"-"`
	SessionID  string `json:"session_id,omitempty"`
	Status     Status `json:"status"`
	CreatedAt  string `json:"created_at"`
	ResolvedAt string `json:"resolved_at,omitempty"`
}

// ErrNotFound is returned when resolving an unknown approval ID.
var ErrNotFound = errors.New("approval request not found")

type pendingEntry struct {
	item   Item
	ch     chan Item
	revise func(string) (string, error)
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
	item, err := b.Review(ctx, sessionID, tool, title, input, "", nil)
	return item.Status == StatusApproved, err
}

// Review waits for a single decision. The tool supplies a pure validator
// that converts an edit into the actual arguments to execute.
func (b *Broker) Review(ctx context.Context, sessionID, tool, title string, input json.RawMessage, editor string, revise func(string) (string, error)) (Item, error) {
	return b.Ask(ctx, Item{SessionID: sessionID, Tool: tool, Title: title, Detail: string(input), Editor: editor}, revise)
}

// Ask is Review with every option.
func (b *Broker) Ask(ctx context.Context, item Item, revise func(string) (string, error)) (Item, error) {
	if err := ctx.Err(); err != nil {
		return Item{}, err
	}
	// Show the user the full input they are approving; cap only pathological sizes.
	if len(item.Detail) > 64*1024 {
		return Item{}, errors.New("approval input exceeds 64 KiB. Request a smaller change")
	}
	item.ID, item.Status, item.CreatedAt = newID(), StatusPending, time.Now().UTC().Format(time.RFC3339)
	entry := &pendingEntry{
		item:   item,
		ch:     make(chan Item, 1),
		revise: revise,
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
		if _, ok := b.pending[item.ID]; !ok {
			// Resolve already won the race and queued the only decision.
			b.mu.Unlock()
			return <-entry.ch, nil
		}
		delete(b.pending, item.ID)
		item.Status = StatusCanceled
		item.ResolvedAt = time.Now().UTC().Format(time.RFC3339)
		b.appendHistoryLocked(item)
		cb := b.onChange
		b.mu.Unlock()
		if cb != nil {
			cb(item)
		}
		return item, ctx.Err()
	}
}

// Resolve completes a pending approval request and unblocks the waiting tool goroutine.
func (b *Broker) Resolve(id string, approved bool) (Item, error) {
	return b.ResolveEdit(id, approved, nil)
}

func (b *Broker) ResolveEdit(id string, approved bool, edit *string) (Item, error) {
	return b.Decide(id, Decision{Approved: approved, Edit: edit})
}

// Decision is the user's answer. Always also allows the same tool for the
// rest of the chat, and Auto all work in its folder.
type Decision struct {
	Approved bool
	Always   bool
	Auto     bool
	Edit     *string
}

func (b *Broker) Decide(id string, d Decision) (Item, error) {
	approved, edit := d.Approved, d.Edit
	b.mu.Lock()
	entry, ok := b.pending[id]
	if !ok {
		b.mu.Unlock()
		return Item{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	item := entry.item
	if d.Always && (!approved || !item.CanAlways) || d.Auto && (!approved || !item.CanAuto) {
		b.mu.Unlock()
		return Item{}, errors.New("this needs a decision every time")
	}
	item.Always, item.Auto = d.Always, d.Auto
	if edit != nil {
		if !approved || entry.revise == nil || len(*edit) > 64*1024 {
			b.mu.Unlock()
			return Item{}, errors.New("invalid approval edit")
		}
		detail, err := entry.revise(*edit)
		if err != nil || len(detail) > 64*1024 {
			b.mu.Unlock()
			if err != nil {
				return Item{}, err
			}
			return Item{}, errors.New("approval input exceeds 64 KiB")
		}
		item.Detail = detail
		item.Edited = true
	}
	delete(b.pending, id)
	if approved {
		item.Status = StatusApproved
	} else {
		item.Status = StatusDenied
	}
	item.ResolvedAt = time.Now().UTC().Format(time.RFC3339)
	b.appendHistoryLocked(item)
	entry.ch <- item
	cb := b.onChange
	b.mu.Unlock()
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
