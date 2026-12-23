package memory

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	maxNote    = 12_000
	maxEntry   = 300
	maxChanges = 200
)

var (
	ErrConflict = errors.New("About me changed since you opened it. Reload it and try again")
	ErrUndo     = errors.New("this was edited since. Change it in About me instead")
	errMissing  = errors.New("no entry matches replaces. Copy the current entry exactly")
)

// Change records one automatic edit to About me, so it can be reviewed and undone.
type Change struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Added   string    `json:"added,omitempty"`
	Removed string    `json:"removed,omitempty"`
	Undone  bool      `json:"undone,omitempty"`
	Line    int       `json:"line"`
}

func revision(content string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
}

// entry strips list markup so a bullet compares equal to its text.
func entry(line string) string {
	line = strings.TrimSpace(line)
	for _, p := range []string{"- ", "* ", "+ "} {
		if rest, ok := strings.CutPrefix(line, p); ok {
			line = rest
			break
		}
	}
	return strings.Join(strings.Fields(line), " ")
}

func findEntry(lines []string, text string) int {
	return slices.IndexFunc(lines, func(l string) bool { return entry(l) != "" && strings.EqualFold(entry(l), entry(text)) })
}

// Known reports whether About me already has this entry.
func (s *Store) Known(text string) bool {
	d, err := s.Get("profile")
	return err == nil && findEntry(strings.Split(d.Content, "\n"), text) >= 0
}

// Remember adds one short entry, updates an existing one or, with no text,
// forgets it. An entry that is already there produces no change.
func (s *Store) Remember(text, replaces string) (Change, error) {
	if strings.ContainsAny(strings.TrimSpace(text), "\r\n") || len(text) > maxEntry {
		return Change{}, fmt.Errorf("use one sentence under %d characters", maxEntry)
	}
	text = strings.TrimSpace(strings.TrimLeft(entry(text), "#"))
	if text == "" && entry(replaces) == "" {
		return Change{}, errors.New("nothing to remember")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.getLocked("profile")
	if err != nil {
		return Change{}, err
	}
	var lines []string
	if body := strings.TrimRight(cur.Content, "\n"); body != "" {
		lines = strings.Split(body, "\n")
	}
	c := Change{ID: rand.Text(), At: time.Now().UTC(), Added: text, Line: len(lines)}
	old := -1
	if entry(replaces) != "" {
		if old = findEntry(lines, replaces); old < 0 {
			return Change{}, errMissing
		}
		c.Line, c.Removed = old, entry(lines[old])
	}
	if text != "" {
		if at := findEntry(lines, text); at >= 0 && (old < 0 || at == old) {
			return Change{}, nil
		} else if at >= 0 {
			c.Added = "" // The new fact is already listed. Only drop the old one.
		}
	}
	switch {
	case old >= 0 && c.Added != "":
		lines[old] = "- " + c.Added
	case old >= 0:
		lines = slices.Delete(lines, old, old+1)
	default:
		lines = append(lines, "- "+c.Added)
	}
	if _, err := s.putLocked("profile", joinLines(lines)); err != nil {
		return Change{}, err
	}
	return c, s.record(c)
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func (s *Store) changesPath() string { return filepath.Join(s.dir, "changes.json") }

func (s *Store) changes() ([]Change, error) {
	raw, err := os.ReadFile(s.changesPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Change
	return list, json.Unmarshal(raw, &list)
}

func (s *Store) saveChanges(list []Change) error {
	raw, err := json.Marshal(list[max(0, len(list)-maxChanges):])
	if err != nil {
		return err
	}
	return writeFile(s.changesPath(), raw)
}

func (s *Store) record(c Change) error {
	list, err := s.changes()
	if err != nil {
		return err
	}
	return s.saveChanges(append(list, c))
}

// Changes lists automatic edits, newest first.
func (s *Store) Changes() ([]Change, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list, err := s.changes()
	slices.Reverse(list)
	return list, err
}

// Undo reverses one change and leaves every other line alone.
func (s *Store) Undo(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.changes()
	if err != nil {
		return err
	}
	at := slices.IndexFunc(list, func(c Change) bool { return c.ID == id })
	if at < 0 || list[at].Undone {
		return ErrUndo
	}
	c := list[at]
	cur, err := s.getLocked("profile")
	if err != nil {
		return err
	}
	var lines []string
	if body := strings.TrimRight(cur.Content, "\n"); body != "" {
		lines = strings.Split(body, "\n")
	}
	line := min(c.Line, len(lines))
	if c.Added != "" {
		if line = findEntry(lines, c.Added); line < 0 {
			return ErrUndo
		}
		lines = slices.Delete(lines, line, line+1)
	}
	if c.Removed != "" && findEntry(lines, c.Removed) < 0 {
		lines = slices.Insert(lines, line, "- "+c.Removed)
	}
	if _, err := s.putLocked("profile", joinLines(lines)); err != nil {
		return err
	}
	list[at].Undone = true
	return s.saveChanges(list)
}
