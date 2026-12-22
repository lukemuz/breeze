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
}

// Store manages the user's pinned Profile & Preferences file under dataDir/memory/.
// Decisions, project notes, open loops and tasks live in the Notebook.
type Store struct {
	mu  sync.RWMutex
	dir string
}

const defaultProfile = `# Profile

- Name: (tell Breeze what to call you)
- Preferences: Concise, direct, action-oriented updates.
- Standing context:
  - Add enduring habits, roles, or preferences you want Breeze to keep in mind.
`

// Open initializes the memory directory and seeds profile.md if missing.
func Open(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, "memory")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	if err := s.seedIfMissing("profile.md", defaultProfile); err != nil {
		return nil, err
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
		return filepath.Join(s.dir, "profile.md"), "Profile & Preferences", nil
	}
	return "", "", fmt.Errorf("unknown memory key %q", key)
}

// List returns the pinned memory documents (Profile & Preferences).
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
	}, nil
}

// Put atomically writes a memory document.
func (s *Store) Put(key, content string) (Doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, title, err := s.pathForKey(key)
	if err != nil {
		return Doc{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return Doc{}, err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return Doc{}, err
	}
	if err := os.Rename(tmp, p); err != nil {
		return Doc{}, err
	}
	return Doc{
		Key:       key,
		Title:     title,
		Content:   content,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// AppendLine appends a bullet or note to the specified memory document.
func (s *Store) AppendLine(key, note string) (Doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.getLocked(key)
	if err != nil {
		return Doc{}, err
	}
	trimmed := strings.TrimSpace(note)
	if trimmed == "" {
		return cur, nil
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(cur.Content, "\n"))
	if b.Len() > 0 {
		b.WriteString("\n")
	}
	if !strings.HasPrefix(trimmed, "-") && !strings.HasPrefix(trimmed, "#") {
		b.WriteString("- ")
	}
	b.WriteString(trimmed)
	b.WriteString("\n")

	p, title, err := s.pathForKey(key)
	if err != nil {
		return Doc{}, err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return Doc{}, err
	}
	if err := os.Rename(tmp, p); err != nil {
		return Doc{}, err
	}
	return Doc{
		Key:       key,
		Title:     title,
		Content:   b.String(),
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// PromptContext formats the user's profile for injection into the system prompt.
func (s *Store) PromptContext() string {
	docs, err := s.List()
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, d := range docs {
		txt := strings.TrimSpace(d.Content)
		if txt == "" {
			continue
		}
		if len(txt) > 3000 {
			txt = txt[:3000] + "\n...(truncated)"
		}
		fmt.Fprintf(&b, "\n--- %s (%s) ---\n%s\n", d.Title, d.Key, txt)
	}
	return b.String()
}
