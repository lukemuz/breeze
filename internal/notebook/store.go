// Package notebook stores portable Markdown. The first line holds Breeze's
// metadata as an invisible Markdown comment. The body remains user-owned.
package notebook

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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
	"unicode/utf8"
)

var ErrConflict = errors.New("this note changed elsewhere. Keep your draft and compare it with the saved version")
var ErrMissing = errors.New("note not found")
var validID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,95}$`)
var validVersion = regexp.MustCompile(`^[0-9]{19}-[a-f0-9]{16}$`)
var checkbox = regexp.MustCompile(`^\s*[-*+] \[([ xX])\]\s+(.+)$`)
var dueDate = regexp.MustCompile(`(?:^|\s)@(\d{4}-\d{2}-\d{2})(?:\s|$)`)

const marker = "<!-- breeze "
const maxSize = 1024 * 1024

type Metadata struct {
	Editor     string `json:"editor,omitempty"`
	SourceChat string `json:"source_chat,omitempty"`
	Title      string `json:"title"`
	Project    string `json:"project"`
	Access     string `json:"access"` // private, selected, local, general, always
	Origin     string `json:"origin,omitempty"`
	Archived   bool   `json:"archived,omitempty"`
}

// InChat reports whether any general chat may find and read the note. The
// other modes need the user to attach it.
func (m Metadata) InChat() bool {
	return !m.Archived && (m.Access == "general" || m.Access == "always")
}

type Note struct {
	Metadata
	ID       string    `json:"id"`
	Body     string    `json:"body"`
	Revision string    `json:"revision"`
	Updated  time.Time `json:"updated"`
	Tasks    []Task    `json:"tasks"`
}
type Task struct {
	Line int    `json:"line"`
	Text string `json:"text"`
	Done bool   `json:"done"`
	Due  string `json:"due,omitempty"`
}
type Store struct {
	mu           sync.RWMutex
	dir, history string
}

func Open(dataDir string) (*Store, error) {
	s := &Store{dir: filepath.Join(dataDir, "notebook"), history: filepath.Join(dataDir, "history", "notes")}
	for _, dir := range []string{s.dir, s.history} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// ParseTasks extracts Markdown checkboxes and optional @YYYY-MM-DD due dates.
func ParseTasks(body string) []Task { return tasks(body) }

// ToggleTaskLine flips one Markdown checkbox at line without altering metadata.
func ToggleTaskLine(body string, line int, done bool) (string, error) {
	for _, t := range tasks(body) {
		if t.Line != line {
			continue
		}
		lines := strings.Split(body, "\n")
		if line < 0 || line >= len(lines) {
			break
		}
		idx := strings.Index(lines[line], "[") + 1
		if idx <= 0 || idx >= len(lines[line]) {
			break
		}
		value := " "
		if done {
			value = "x"
		}
		lines[line] = lines[line][:idx] + value + lines[line][idx+1:]
		return strings.Join(lines, "\n"), nil
	}
	return "", errors.New("task no longer exists")
}

// Tasks are derived on read. A line number only identifies a task in the
// exact revision it came from, including after edits made in another app.
func tasks(body string) []Task {
	out := []Task{}
	fence := ""
	for i, line := range strings.Split(body, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "~~~") || strings.HasPrefix(trim, "```") {
			if fence == "" {
				fence = trim[:3]
			} else if fence == trim[:3] {
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		m := checkbox.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		t := Task{Line: i, Text: strings.TrimSpace(m[2]), Done: m[1] != " "}
		if d := dueDate.FindStringSubmatch(t.Text); d != nil {
			if _, err := time.Parse("2006-01-02", d[1]); err == nil {
				t.Due = d[1]
				t.Text = strings.TrimSpace(strings.Replace(t.Text, "@"+d[1], "", 1))
			}
		}
		out = append(out, t)
	}
	return out
}

func read(path, id string) (Note, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Note{}, ErrMissing
	}
	if err != nil {
		return Note{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSize+4096 {
		return Note{}, fmt.Errorf("unreadable note %s", id)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Note{}, err
	}
	if !utf8.Valid(raw) {
		return Note{}, fmt.Errorf("invalid encoding in %s", id)
	}
	n := Note{ID: id, Updated: info.ModTime().UTC(), Body: string(raw), Revision: fmt.Sprintf("%x", sha256.Sum256(raw))}
	n.Title = id
	n.Access = "private"
	if strings.HasPrefix(n.Body, marker) {
		header, rest, _ := strings.Cut(n.Body, "\n")
		header = strings.TrimSuffix(header, "\r")
		if !strings.HasSuffix(header, " -->") || json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(header, marker), " -->")), &n.Metadata) != nil {
			return Note{}, fmt.Errorf("invalid metadata for %s", id)
		}
		n.Body = rest
	}
	n.Tasks = tasks(n.Body)
	return n, nil
}

// The membership key is independent of the display title. Never use the
// supplied name as a path. A linked directory stays entirely untouched.
func (s *Store) Folder(name string) string {
	if name == "" {
		return s.dir
	}
	slug := strings.Trim(regexp.MustCompile("[^a-z0-9]+").ReplaceAllString(strings.ToLower(name), "-"), "-")
	hash := sha256.Sum256([]byte(name))
	return filepath.Join(s.dir, fmt.Sprintf("folder-%s-%x", slug[:min(40, len(slug))], hash[:8]))
}

func (s *Store) EnsureFolder(name string) (string, error) {
	dir := s.Folder(name)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return "", ErrMissing
	}
	return dir, nil
}

func (s *Store) dirs() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	dirs := []string{s.dir}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "folder-") {
			dirs = append(dirs, filepath.Join(s.dir, entry.Name()))
		}
	}
	return dirs, nil
}
func (s *Store) locate(id string) (Note, string, error) {
	if !validID.MatchString(id) {
		return Note{}, "", ErrMissing
	}
	dirs, err := s.dirs()
	if err != nil {
		return Note{}, "", err
	}
	for _, dir := range dirs {
		path := filepath.Join(dir, id+".md")
		n, err := read(path, id)
		if !errors.Is(err, ErrMissing) {
			return n, path, err
		}
	}
	return Note{}, "", ErrMissing
}
func (s *Store) get(id string) (Note, error) { n, _, err := s.locate(id); return n, err }
func (s *Store) Get(id string) (Note, error) { s.mu.RLock(); defer s.mu.RUnlock(); return s.get(id) }

func (s *Store) List() ([]Note, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	dirs, err := s.dirs()
	if err != nil {
		return nil, err
	}
	out := []Note{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			id, ok := strings.CutSuffix(entry.Name(), ".md")
			if !ok || !validID.MatchString(id) || !entry.Type().IsRegular() {
				continue
			}
			n, err := read(filepath.Join(dir, entry.Name()), id)
			if err != nil {
				return nil, err
			}
			out = append(out, n)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}

func (s *Store) Save(n Note) (Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(n)
}
func (s *Store) save(n Note) (Note, error) {
	n.Title = strings.TrimSpace(n.Title)
	n.Project = strings.TrimSpace(n.Project)
	if n.Title == "" || len(n.Title) > 240 || len(n.Project) > 120 || strings.ContainsAny(n.Title+n.Project, "\r\n") || len(n.Body) > maxSize {
		return Note{}, errors.New("use a short title and project name and a note under 1 MiB")
	}
	switch n.Access {
	case "":
		n.Access = "private"
	case "private", "local", "selected", "general", "always":
	default:
		return Note{}, errors.New("unknown note access")
	}
	if n.Origin != "assistant" {
		n.Origin = ""
	}
	var from string
	if n.ID == "" {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return Note{}, err
		}
		slug := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(n.Title), "-")
		slug = strings.Trim(slug[:min(len(slug), 55)], "-")
		if slug == "" {
			slug = "note"
		}
		n.ID = slug + "-" + hex.EncodeToString(b[:])
		if _, err := s.get(n.ID); !errors.Is(err, ErrMissing) {
			return Note{}, ErrConflict
		}
	} else {
		old, path, err := s.locate(n.ID)
		from = path
		if err != nil {
			return Note{}, err
		}
		if old.Revision != n.Revision {
			return Note{}, ErrConflict
		}
		n.Origin = old.Origin
		n.SourceChat = old.SourceChat
		if n.Metadata == old.Metadata && n.Body == old.Body {
			return old, nil
		}
		dir := filepath.Join(s.history, n.ID)
		if err = os.MkdirAll(dir, 0700); err != nil {
			return Note{}, err
		}
		prev := filepath.Join(dir, fmt.Sprintf("%019d-%s.md", time.Now().UnixNano(), old.Revision[:16]))
		if err = write(prev, old); err != nil {
			return Note{}, err
		}
	}
	dir, err := s.EnsureFolder(n.Project)
	if err != nil {
		return Note{}, err
	}
	to := filepath.Join(dir, n.ID+".md")
	if from != "" && from != to {
		if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) {
			return Note{}, ErrConflict
		}
		if err := os.Rename(from, to); err != nil {
			return Note{}, err
		}
	}
	if err := write(to, n); err != nil {
		return Note{}, err
	}
	return s.get(n.ID)
}
func write(path string, n Note) error {
	meta, err := json.Marshal(n.Metadata)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".note-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(marker + string(meta) + " -->\n" + n.Body)
	if err == nil {
		err = f.Sync()
	}
	if cl := f.Close(); err == nil {
		err = cl
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func (s *Store) History(id string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.get(id); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(s.history, id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	out := []string{}
	for i := len(entries) - 1; i >= 0; i-- {
		name := strings.TrimSuffix(entries[i].Name(), ".md")
		if validVersion.MatchString(name) {
			out = append(out, name)
		}
	}
	return out, nil
}
func (s *Store) Version(id, v string) (Note, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !validID.MatchString(id) || !validVersion.MatchString(v) {
		return Note{}, ErrMissing
	}
	return read(filepath.Join(s.history, id, v+".md"), id)
}

// Earlier returns the saved version of a note with the given revision.
func (s *Store) Earlier(id, revision string) (Note, error) {
	versions, err := s.History(id)
	if err != nil {
		return Note{}, err
	}
	for _, v := range versions {
		if _, rev, _ := strings.Cut(v, "-"); strings.HasPrefix(revision, rev) {
			return s.Version(id, v)
		}
	}
	return Note{}, ErrMissing
}
func (s *Store) Toggle(id, revision string, line int, done bool) (Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.get(id)
	if err != nil {
		return Note{}, err
	}
	if n.Revision != revision {
		return Note{}, ErrConflict
	}
	if n.Archived {
		return Note{}, errors.New("restore the archived note first")
	}
	next, err := ToggleTaskLine(n.Body, line, done)
	if err != nil {
		return Note{}, err
	}
	n.Body = next
	n.Editor = ""
	return s.save(n)
}
