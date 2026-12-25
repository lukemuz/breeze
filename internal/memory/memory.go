package memory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Doc describes an editable plain-text memory document.
type Doc struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	UpdatedAt string `json:"updated_at"`
	Revision  string `json:"revision"`
}

// Store manages the "About me" note at dataDir/memory/profile.md.
// Decisions, project notes, open loops and tasks live in the Notebook.
type Store struct {
	mu  sync.RWMutex
	dir string
}

// Earlier versions seeded this placeholder. It taught the model nothing about
// the user, so an untouched copy is emptied.
const oldPlaceholder = `# Profile

- Name: (tell Breeze what to call you)
- Preferences: Concise, direct, action-oriented updates.
- Standing context:
  - Add enduring habits, roles, or preferences you want Breeze to keep in mind.
`

// Open initializes the memory directory and creates an empty note if missing.
func Open(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, "memory")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	if err := s.seedIfMissing("profile.md", ""); err != nil {
		return nil, err
	}
	if d, err := s.getLocked("profile"); err == nil && d.Content == oldPlaceholder {
		if err := os.WriteFile(filepath.Join(dir, "profile.md"), nil, 0o600); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) seedIfMissing(rel, body string) error {
	p := filepath.Join(s.dir, rel)
	if _, err := os.Stat(p); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(p, []byte(body), 0o600)
}

func (s *Store) pathForKey(key string) (string, string, error) {
	if key == "profile" {
		return filepath.Join(s.dir, "profile.md"), "About me", nil
	}
	return "", "", fmt.Errorf("unknown memory key %q", key)
}

// List returns the pinned memory documents (About me).
func (s *Store) List() ([]Doc, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, err := s.getLocked("profile")
	if err != nil {
		return nil, err
	}
	return []Doc{d}, nil
}

// Get reads the profile document ("profile").
func (s *Store) Get(key string) (Doc, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getLocked(key)
}

func (s *Store) getLocked(key string) (Doc, error) {
	p, title, err := s.pathForKey(key)
	if err != nil {
		return Doc{}, err
	}
	info, err := os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		return Doc{
			Key:       key,
			Title:     title,
			Content:   "",
			UpdatedAt: time.Now().UTC().Format(time.RFC3339),
			Revision:  revision(""),
		}, nil
	}
	if err != nil {
		return Doc{}, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Doc{}, err
	}
	return Doc{
		Key:       key,
		Title:     title,
		Content:   string(b),
		UpdatedAt: info.ModTime().UTC().Format(time.RFC3339),
		Revision:  revision(string(b)),
	}, nil
}

// Put replaces the note. A revision guards against overwriting something
// Breeze remembered while the user was editing.
func (s *Store) Put(key, content, expected string) (Doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.getLocked(key)
	if err != nil {
		return Doc{}, err
	}
	if expected != "" && expected != cur.Revision {
		return Doc{}, ErrConflict
	}
	return s.putLocked(key, content)
}

func (s *Store) putLocked(key, content string) (Doc, error) {
	p, _, err := s.pathForKey(key)
	if err != nil {
		return Doc{}, err
	}
	if len(content) > maxNote {
		return Doc{}, fmt.Errorf("About me is limited to %d characters because every chat reads it. Move details into other notes", maxNote)
	}
	if err := writeFile(p, []byte(content)); err != nil {
		return Doc{}, err
	}
	return s.getLocked(key)
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// PromptContext is the note as every chat sees it.
func (s *Store) PromptContext() string {
	d, err := s.Get("profile")
	if err != nil {
		return ""
	}
	// Files edited outside Breeze can exceed the limit.
	text := strings.TrimSpace(d.Content)
	if len(text) > maxNote {
		text = strings.ToValidUTF8(text[:maxNote], "") + "\n...(truncated)"
	}
	return text
}
