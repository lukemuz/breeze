package artifacts

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed tasks.html
var sharedTasks string

// Meta describes one living HTML artifact stored under ~/.breeze/artifacts/.
type Meta struct {
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	Pinned        bool   `json:"pinned"`
	RefreshPrompt string `json:"refresh_prompt"`
	UpdatedAt     string `json:"updated_at"`
	// Chat is where Breeze last worked on it.
	Chat string `json:"chat,omitempty"`
	// Folder retains scope after the originating conversation is deleted.
	Folder string `json:"folder,omitempty"`
}

// Artifact pairs Meta with its full HTML source.
type Artifact struct {
	Meta
	HTML string `json:"html"`
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// SanitizeSlug normalizes an arbitrary title or slug into a safe filename slug.
func SanitizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 60 {
		out = strings.Trim(out[:60], "-")
	}
	if out == "" {
		return "artifact"
	}
	return out
}

// Store persists living HTML artifacts + metadata + optional interactive JSON state on disk.
type Store struct {
	mu  sync.RWMutex
	dir string
}

// Open initializes dataDir/artifacts and seeds helpful starter artifacts if empty.
func Open(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, "artifacts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	// Seed starters only once: deleting them should not bring them back.
	marker := filepath.Join(dir, ".seeded")
	_, markerErr := os.Stat(marker)
	hasAny := false
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".html") {
			hasAny = true
			break
		}
	}
	if !hasAny && errors.Is(markerErr, os.ErrNotExist) {
		_, _ = s.Put(Meta{
			Slug:          "focus-board",
			Title:         "Project progress",
			Description:   "Completion and deadlines for a task list you share.",
			Pinned:        true,
			RefreshPrompt: "Refine my project progress artifact. Keep using breeze.getTasks and setTaskDone.",
		}, strings.Replace(sharedTasks, "IS_WEEK", "false", 1))

		_, _ = s.Put(Meta{
			Slug:          "week-planner",
			Title:         "Seven days",
			Description:   "Upcoming deadlines for a shared task list.",
			Pinned:        true,
			RefreshPrompt: "Refine my rolling seven day view. Keep using breeze.getTasks and setTaskDone.",
		}, strings.Replace(sharedTasks, "IS_WEEK", "true", 1))
	}
	for slug, week := range map[string]string{"focus-board": "false", "week-planner": "true"} {
		s.renewStarter(slug, strings.Replace(sharedTasks, "IS_WEEK", week, 1))
	}
	if errors.Is(markerErr, os.ErrNotExist) {
		_ = os.WriteFile(marker, []byte("starter artifacts seeded\n"), 0o600)
	}
	return s, nil
}

// Starter artifacts as earlier versions shipped them.
var oldStarters = map[string]bool{
	"74b8ffa0611ec720477587fa69d977bf40c37fcc6876c4ed80b0a7dfc48eff26": true,
	"a96bc9ab98bc741d043f6cc90c71b290e5f6c6d929906870a2a43a3f19a384fa": true,
}

// renewStarter brings a starter artifact nobody has changed up to date.
func (s *Store) renewStarter(slug, html string) {
	path := filepath.Join(s.dir, slug+".html")
	old, err := os.ReadFile(path)
	if err == nil && oldStarters[fmt.Sprintf("%x", sha256.Sum256(old))] {
		_ = atomicWrite(path, []byte(html))
	}
}

func (s *Store) paths(slug string) (htmlPath, metaPath, dataPath string, err error) {
	if !slugRe.MatchString(slug) {
		return "", "", "", fmt.Errorf("invalid artifact slug %q", slug)
	}
	return filepath.Join(s.dir, slug+".html"),
		filepath.Join(s.dir, slug+".meta.json"),
		filepath.Join(s.dir, slug+".data.json"),
		nil
}

// List returns metadata for all artifacts (pinned first, then newest updated).
func (s *Store) List() ([]Meta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var out []Meta
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".html") {
			continue
		}
		slug := strings.TrimSuffix(e.Name(), ".html")
		m, err := s.readMetaLocked(slug)
		if err != nil {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	if out == nil {
		out = []Meta{}
	}
	return out, nil
}

func (s *Store) readMetaLocked(slug string) (Meta, error) {
	htmlPath, metaPath, _, err := s.paths(slug)
	if err != nil {
		return Meta{}, err
	}
	info, err := os.Stat(htmlPath)
	if err != nil {
		return Meta{}, err
	}
	m := Meta{
		Slug:      slug,
		Title:     slug,
		UpdatedAt: info.ModTime().UTC().Format(time.RFC3339),
	}
	if b, err := os.ReadFile(metaPath); err == nil {
		_ = json.Unmarshal(b, &m)
		m.Slug = slug
		if m.Title == "" {
			m.Title = slug
		}
		if m.UpdatedAt == "" {
			m.UpdatedAt = info.ModTime().UTC().Format(time.RFC3339)
		}
	}
	return m, nil
}

// Get loads one artifact's metadata and HTML.
func (s *Store) Get(slug string) (Artifact, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	htmlPath, _, _, err := s.paths(slug)
	if err != nil {
		return Artifact{}, err
	}
	b, err := os.ReadFile(htmlPath)
	if err != nil {
		return Artifact{}, err
	}
	m, err := s.readMetaLocked(slug)
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{Meta: m, HTML: string(b)}, nil
}

// Put atomically creates or updates an HTML artifact and its metadata.
func (s *Store) Put(meta Meta, html string) (Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.put(meta, html)
}

func (s *Store) put(meta Meta, html string) (Artifact, error) {
	slug := SanitizeSlug(meta.Slug)
	if meta.Slug == "" {
		slug = SanitizeSlug(meta.Title)
	}
	_, metaPath, _, err := s.paths(slug)
	if err != nil {
		return Artifact{}, err
	}

	// Preserve existing metadata fields if updating HTML only.
	if existing, err := s.readMetaLocked(slug); err == nil {
		meta.Pinned = existing.Pinned
		if meta.Title == "" {
			meta.Title = existing.Title
		}
		if meta.Description == "" {
			meta.Description = existing.Description
		}
		if meta.RefreshPrompt == "" {
			meta.RefreshPrompt = existing.RefreshPrompt
		}
		if meta.Chat == "" {
			meta.Chat, meta.Folder = existing.Chat, existing.Folder
		}
	}

	meta.Slug = slug
	if meta.Title == "" {
		meta.Title = slug
	}
	meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	if err := s.writeHTML(slug, html); err != nil {
		return Artifact{}, err
	}
	mb, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return Artifact{}, err
	}
	if err := atomicWrite(metaPath, append(mb, '\n')); err != nil {
		return Artifact{}, err
	}
	return Artifact{Meta: meta, HTML: html}, nil
}

// RekeyChat keeps artifacts with their original conversation when the
// default chat is archived and its name becomes available for reuse.
func (s *Store) RekeyChat(from, to string) error {
	return s.moveChat(from, to, "")
}

func (s *Store) DetachChat(from, folder string) error {
	return s.moveChat(from, "", folder)
}

func (s *Store) moveChat(from, to, folder string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		slug, ok := strings.CutSuffix(entry.Name(), ".html")
		if !ok {
			continue
		}
		m, err := s.readMetaLocked(slug)
		if err != nil || m.Chat != from {
			continue
		}
		m.Chat, m.Folder = to, folder
		if err := s.writeMeta(m); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) writeMeta(m Meta) error {
	_, path, _, err := s.paths(m.Slug)
	if err != nil {
		return err
	}
	mb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, append(mb, '\n'))
}

// SetPinned toggles sidebar pinning on an artifact.
func (s *Store) SetPinned(slug string, pinned bool) (Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readMetaLocked(slug)
	if err != nil {
		return Meta{}, err
	}
	m.Pinned = pinned
	return m, s.writeMeta(m)
}

// Delete removes an artifact with its data and every version.
func (s *Store) Delete(slug string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.remove(slug); err != nil {
		return err
	}
	return os.RemoveAll(s.history(slug))
}

func (s *Store) remove(slug string) error {
	htmlPath, metaPath, dataPath, err := s.paths(slug)
	if err != nil {
		return err
	}
	for _, p := range []string{htmlPath, metaPath, dataPath, htmlPath + ".previous", dataPath + ".previous"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return os.RemoveAll(s.versionDir(slug))
}

// GetData returns the optional persisted JSON blob for an interactive HTML artifact.
func (s *Store) GetData(slug string) (json.RawMessage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, _, dataPath, err := s.paths(slug)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(dataPath)
	if errors.Is(err, os.ErrNotExist) {
		return json.RawMessage(`{}`), nil
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		return json.RawMessage(`{}`), nil
	}
	return json.RawMessage(b), nil
}

// Snapshot binds an approval to both the app code and its data. Metadata
// such as sidebar pinning has no effect on the approved operation.
func (s *Store) Snapshot(slug string) (json.RawMessage, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot(slug)
}
func (s *Store) snapshot(slug string) (json.RawMessage, string, error) {
	html, _, data, err := s.paths(slug)
	if err != nil {
		return nil, "", err
	}
	code, err := os.ReadFile(html)
	if err != nil {
		return nil, "", err
	}
	raw, err := os.ReadFile(data)
	if errors.Is(err, os.ErrNotExist) {
		raw = []byte("{}")
	} else if err != nil {
		return nil, "", err
	}
	if !json.Valid(raw) {
		return nil, "", errors.New("cannot read app data")
	}
	rev := fmt.Sprintf("%x-%x", sha256.Sum256(code), sha256.Sum256(raw))
	return raw, rev, nil
}

func (s *Store) ApplyData(slug, revision string, raw json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, current, err := s.snapshot(slug)
	if err != nil {
		return err
	}
	if revision != current {
		return errors.New("app or data changed. Request a new proposal")
	}
	return s.putData(slug, raw)
}

// PutData saves a JSON state blob for an interactive HTML artifact.
func (s *Store) PutData(slug string, raw json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.putData(slug, raw)
}

func (s *Store) putData(slug string, raw json.RawMessage) error {
	_, _, dataPath, err := s.paths(slug)
	if err != nil {
		return err
	}
	if !json.Valid(raw) {
		return errors.New("artifact data must be valid JSON")
	}
	if _, err := os.Stat(dataPath); errors.Is(err, os.ErrNotExist) {
		if err := atomicWrite(dataPath, []byte("{}")); err != nil {
			return err
		}
	}
	return replace(dataPath, raw)
}

// replace keeps one previous copy of the app data. UndoData swaps the two, so
// going back can itself be undone.
func replace(path string, data []byte) error {
	old, err := os.ReadFile(path)
	if err == nil {
		if bytes.Equal(old, data) {
			return nil
		}
		if err = atomicWrite(path+".previous", old); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return atomicWrite(path, data)
}

// UndoData puts back the app data from before its last change.
func (s *Store) UndoData(slug string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _, path, err := s.paths(slug)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(path + ".previous")
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("no earlier data available")
	}
	if err != nil {
		return err
	}
	return replace(path, old)
}

func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
