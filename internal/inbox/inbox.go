// Package inbox stores the calm, dismissible updates shown under "Updates" in
// Today: surfaced goal reports, finished worker jobs and system notices.
package inbox

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// MaxItems bounds the stored history.
const MaxItems = 100

// Item is one update card.
type Item struct {
	RunID     string     `json:"run_id,omitempty"`
	Verified  *time.Time `json:"verified,omitempty"`
	ID        string     `json:"id"`
	Kind      string     `json:"kind"` // "goal" | "job" | "notice"
	GoalID    string     `json:"goal_id,omitempty"`
	Outcome   string     `json:"outcome,omitempty"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	CreatedAt time.Time  `json:"created_at"`
	Dismissed bool       `json:"dismissed"`
}

// Store persists items in dataDir/inbox.json.
type Store struct {
	mu       sync.Mutex
	path     string
	items    []Item // newest first
	onChange func()
}

// Open loads (or creates) the inbox.
func Open(dataDir string, onChange func()) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dataDir, "inbox.json"), onChange: onChange}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(b, &s.items); err != nil {
		return nil, err
	}
	return s, nil
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "in_" + hex.EncodeToString(b[:])
}

// Add prepends an item and persists.
func (s *Store) Add(item Item) (Item, error) {
	if item.ID == "" {
		item.ID = newID()
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	item.Body = strings.TrimSpace(item.Body)
	s.mu.Lock()
	s.items = append([]Item{item}, s.items...)
	if len(s.items) > MaxItems {
		s.items = s.items[:MaxItems]
	}
	err := s.saveLocked()
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return item, err
}

// Dismiss hides an item from the active list.
func (s *Store) Dismiss(id string) error {
	s.mu.Lock()
	found := false
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].Dismissed = true
			found = true
			break
		}
	}
	var err error
	if found {
		err = s.saveLocked()
	}
	cb := s.onChange
	s.mu.Unlock()
	if !found {
		return errors.New("inbox item not found")
	}
	if cb != nil {
		cb()
	}
	return err
}

// DismissGoal hides every item belonging to a goal (used when a goal is deleted).
func (s *Store) DismissGoal(goalID string) {
	s.mu.Lock()
	changed := false
	for i := range s.items {
		if s.items[i].GoalID == goalID && !s.items[i].Dismissed {
			s.items[i].Dismissed = true
			changed = true
		}
	}
	if changed {
		_ = s.saveLocked()
	}
	cb := s.onChange
	s.mu.Unlock()
	if changed && cb != nil {
		cb()
	}
}

// Active returns non-dismissed items, newest first.
func (s *Store) Active() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Item, 0, len(s.items))
	for _, it := range s.items {
		if !it.Dismissed {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
