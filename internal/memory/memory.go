// Package memory keeps what Breeze knows about the user in an ordinary note
// called About me. Like any note marked for every chat, all models read it.
// This package only adds and removes single entries, so each can be undone.
package memory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/lukemuz/breeze/internal/notebook"
)

const title = "About me"

type Store struct {
	mu   sync.RWMutex
	dir  string
	book *notebook.Store
}

// Earlier versions seeded this placeholder. It says nothing about the user.
const oldPlaceholder = `# Profile

- Name: (tell Breeze what to call you)
- Preferences: Concise, direct, action-oriented updates.
- Standing context:
  - Add enduring habits, roles, or preferences you want Breeze to keep in mind.
`

// Open finds the note. Older versions kept it apart from the others, so their
// text moves into one.
func Open(dataDir string, book *notebook.Store) (*Store, error) {
	s := &Store{dir: filepath.Join(dataDir, "memory"), book: book}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	old := filepath.Join(s.dir, "profile.md")
	raw, err := os.ReadFile(old)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if text := string(raw); strings.TrimSpace(text) != "" && text != oldPlaceholder {
		n, err := s.note()
		if err != nil {
			return nil, err
		}
		if !strings.Contains(n.Body, strings.TrimSpace(text)) {
			n.Body = strings.TrimLeft(strings.TrimRight(n.Body, "\n")+"\n"+text, "\n")
			if err := s.save(n); err != nil {
				return nil, fmt.Errorf("move About me into a note: %w", err)
			}
		}
	}
	return s, os.Rename(old, old+".imported")
}

func (s *Store) idPath() string { return filepath.Join(s.dir, "note") }

// ID is the note's, or empty while there is nothing in it.
func (s *Store) ID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, err := s.note()
	if err != nil {
		return ""
	}
	return n.ID
}

// note loads About me, by the ID it had last or by its title. It returns a
// new note, not yet saved, if there is none.
func (s *Store) note() (notebook.Note, error) {
	if id, err := os.ReadFile(s.idPath()); err == nil {
		if n, err := s.book.Get(strings.TrimSpace(string(id))); err == nil && !n.Archived {
			return n, nil
		}
	}
	list, err := s.book.List()
	if err != nil {
		return notebook.Note{}, err
	}
	for _, n := range list {
		if n.Project == "" && n.Title == title && !n.Archived {
			return n, nil
		}
	}
	return notebook.Note{Metadata: notebook.Metadata{Title: title, Access: "always"}}, nil
}

func (s *Store) save(n notebook.Note) error {
	n.Editor = "Breeze"
	saved, err := s.book.Save(n)
	if err != nil {
		return err
	}
	if n.ID != "" {
		return nil
	}
	return writeFile(s.idPath(), []byte(saved.ID))
}

func writeFile(path string, data []byte) error {
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
