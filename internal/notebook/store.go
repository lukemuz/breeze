// Package notebook stores notes as plain Markdown files that belong to the user.
// What only Breeze needs to know about them is in a private index.
package notebook

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lukemuz/breeze/internal/localfile"
	"github.com/lukemuz/breeze/internal/shelf"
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
	ID string `json:"id"`
	// File is its name in the folder.
	File     string    `json:"file,omitempty"`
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
	mu      sync.Mutex
	files   *shelf.Shelf
	path    string
	index   map[string]entry
	history string
}

// entry is what Breeze knows about one note besides its text.
type entry struct {
	Metadata
	File string `json:"file"`
	// Sum is the text's checksum when Breeze last saw it.
	Sum string `json:"sum"`
}

const extension = ".md"

func Open(dataDir string, files *shelf.Shelf) (*Store, error) {
	s := &Store{
		files: files, path: filepath.Join(dataDir, "notes.json"), index: map[string]entry{},
		history: filepath.Join(dataDir, "history", "notes"),
	}
	if err := os.MkdirAll(s.history, 0700); err != nil {
		return nil, err
	}
	err := localfile.Read(s.path, &s.index)
	if errors.Is(err, os.ErrNotExist) {
		if err := s.adopt(filepath.Join(dataDir, "notebook")); err != nil {
			return nil, err
		}
		return s, s.keep()
	}
	if err != nil || s.index == nil {
		return nil, errors.New("cannot read notes.json")
	}
	return s, nil
}

func (s *Store) keep() error { return localfile.Save(s.path, s.index) }

// adopt copies the notes of earlier versions, which kept them in Breeze's
// private storage under their IDs. The originals stay where they are.
func (s *Store) adopt(old string) error {
	entries, err := os.ReadDir(old)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dirs := []string{old}
	for _, d := range entries {
		if d.IsDir() && strings.HasPrefix(d.Name(), "folder-") {
			dirs = append(dirs, filepath.Join(old, d.Name()))
		}
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		for _, f := range entries {
			id, ok := strings.CutSuffix(f.Name(), extension)
			if !ok || !validID.MatchString(id) || !f.Type().IsRegular() {
				continue
			}
			n, err := read(filepath.Join(dir, f.Name()), id)
			if err != nil {
				log.Printf("breeze: left %s in %s: %v", f.Name(), dir, err)
				continue
			}
			to, err := s.files.Ensure(n.Project)
			if err != nil {
				return err
			}
			name := s.files.Same(n.Project, n.Title, extension, []byte(n.Body), func(file string) bool { return s.named(n.Project, file) != "" }) + extension
			if name == extension {
				name = shelf.Free(to, n.Title, "", extension) + extension
				if err := shelf.Write(filepath.Join(to, name), []byte(n.Body)); err != nil {
					return err
				}
			}
			if err := os.Chtimes(filepath.Join(to, name), n.Updated, n.Updated); err != nil {
				return err
			}
			s.index[id] = entry{n.Metadata, name, shelf.Sum([]byte(n.Body))}
		}
	}
	return nil
}

func (s *Store) named(folder, file string) string {
	for id, e := range s.index {
		if e.Project == folder && e.File == file {
			return id
		}
	}
	return ""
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

// text reads a file the way every note is read.
func text(path string, limit int64) (string, time.Time, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", time.Time{}, ErrMissing
	}
	if err != nil {
		return "", time.Time{}, err
	}
	name := filepath.Base(path)
	if !info.Mode().IsRegular() || info.Size() > limit {
		return "", time.Time{}, fmt.Errorf("unreadable note %s", name)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", time.Time{}, err
	}
	if !utf8.Valid(raw) {
		return "", time.Time{}, fmt.Errorf("invalid encoding in %s", name)
	}
	return string(raw), info.ModTime().UTC(), nil
}

// read loads a saved version, which starts with its metadata as a comment.
func read(path, id string) (Note, error) {
	raw, at, err := text(path, maxSize+4096)
	if err != nil {
		return Note{}, err
	}
	n := Note{ID: id, Updated: at, Body: raw, Revision: shelf.Sum([]byte(raw))}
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

// whole is a note with its metadata, as versions are saved. Its checksum is the
// note's revision, so a change to either is a change to the note.
func whole(n Note) ([]byte, error) {
	meta, err := json.Marshal(n.Metadata)
	return []byte(marker + string(meta) + " -->\n" + n.Body), err
}

// Folder is where the notes of a folder are. It may not exist yet.
func (s *Store) Folder(name string) string { return s.files.Dir(name) }

func (s *Store) EnsureFolder(name string) (string, error) { return s.files.Ensure(name) }

// Folders lists the folders that exist on disk.
func (s *Store) Folders() []string { return s.files.Folders() }

func (s *Store) load(id string) (Note, error) {
	e := s.index[id]
	body, at, err := text(filepath.Join(s.files.Dir(e.Project), e.File), maxSize)
	if err != nil {
		return Note{}, err
	}
	n := Note{Metadata: e.Metadata, ID: id, File: e.File, Body: body, Updated: at, Tasks: tasks(body)}
	raw, err := whole(n)
	n.Revision = shelf.Sum(raw)
	return n, err
}

func newID(title string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	slug := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(title), "-")
	slug = strings.Trim(slug[:min(len(slug), 55)], "-")
	if slug == "" {
		slug = "note"
	}
	return slug + "-" + hex.EncodeToString(b[:]), nil
}

// catchUp matches the index to the files, which people may add, edit, move,
// rename and delete in any app. The index keeps notes whose file is gone, in
// case it comes back.
func (s *Store) catchUp() error {
	type place struct{ folder, file string }
	known := map[place]string{}
	gone := map[string]bool{}
	for id, e := range s.index {
		known[place{e.Project, e.File}] = id
		gone[id] = true
	}
	var loose []place
	for _, folder := range append([]string{""}, s.files.Folders()...) {
		for _, file := range s.files.Files(folder, extension) {
			if id := known[place{folder, file}]; id != "" {
				delete(gone, id)
			} else {
				loose = append(loose, place{folder, file})
			}
		}
	}
	// A new file is there for chats to use. While a private note is missing,
	// a new file may be that note after an edit, so it stays private too.
	access := "general"
	var missing []string
	for id := range gone {
		missing = append(missing, id)
		if e := s.index[id]; !e.InChat() && !e.Archived {
			access = "private"
		}
	}
	sort.Strings(missing)
	changed := false
	renamed := map[string]string{}
	for _, p := range loose {
		if to := renamed[p.folder]; to != "" {
			p.folder = to
		}
		body, _, err := text(filepath.Join(s.files.Dir(p.folder), p.file), maxSize)
		if err != nil {
			continue
		}
		sum, title := shelf.Sum([]byte(body)), strings.TrimSuffix(p.file, extension)
		at := slices.IndexFunc(missing, func(id string) bool { return s.index[id].Sum == sum })
		if at < 0 {
			id, err := newID(title)
			if err != nil {
				return err
			}
			s.index[id] = entry{Metadata{Title: title, Project: p.folder, Access: access}, p.file, sum}
		} else {
			id := missing[at]
			missing = slices.Delete(missing, at, at+1)
			e := s.index[id]
			if e.Project != p.folder && s.files.Moved(e.Project, p.folder) {
				renamed[p.folder] = e.Project
				p.folder = e.Project
			}
			if e.File != p.file {
				e.Title = title
			}
			e.Project, e.File = p.folder, p.file
			s.index[id] = e
		}
		changed = true
	}
	if changed {
		return s.keep()
	}
	return nil
}

func (s *Store) get(id string) (Note, error) {
	if _, ok := s.index[id]; !ok || !validID.MatchString(id) {
		return Note{}, ErrMissing
	}
	n, err := s.load(id)
	if errors.Is(err, ErrMissing) {
		if err := s.catchUp(); err != nil {
			return Note{}, err
		}
		n, err = s.load(id)
	}
	return n, err
}
func (s *Store) Get(id string) (Note, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.get(id) }

func (s *Store) List() ([]Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.catchUp(); err != nil {
		return nil, err
	}
	out := []Note{}
	changed := false
	for id, e := range s.index {
		n, err := s.load(id)
		if errors.Is(err, ErrMissing) {
			continue
		}
		if err != nil {
			// One file that is not text must not hide all the others.
			log.Printf("breeze: skipped a note: %v", err)
			continue
		}
		if sum := shelf.Sum([]byte(n.Body)); sum != e.Sum {
			e.Sum, changed = sum, true
			s.index[id] = e
		}
		out = append(out, n)
	}
	if changed {
		if err := s.keep(); err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Updated.Equal(out[j].Updated) {
			return out[i].ID < out[j].ID
		}
		return out[i].Updated.After(out[j].Updated)
	})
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
	var old Note
	if n.ID == "" {
		id, err := newID(n.Title)
		if err != nil {
			return Note{}, err
		}
		n.ID = id
	} else {
		var err error
		if old, err = s.get(n.ID); err != nil {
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
		raw, err := whole(old)
		if err != nil {
			return Note{}, err
		}
		if err = shelf.Write(filepath.Join(dir, fmt.Sprintf("%019d-%s.md", time.Now().UnixNano(), old.Revision[:16])), raw); err != nil {
			return Note{}, err
		}
	}
	dir, err := s.files.Ensure(n.Project)
	if err != nil {
		return Note{}, err
	}
	e := entry{n.Metadata, old.File, shelf.Sum([]byte(old.Body))}
	if n.Title != old.Title || n.Project != old.Project || old.File == "" {
		current := ""
		if n.Project == old.Project {
			current = strings.TrimSuffix(old.File, extension)
		}
		e.File = shelf.Free(dir, n.Title, current, extension) + extension
	}
	to := filepath.Join(dir, e.File)
	// Move first, then change the text. If Breeze stops in between, the file
	// is still recognized by what it says.
	if from := filepath.Join(s.files.Dir(old.Project), old.File); old.File != "" && from != to {
		if err := os.Rename(from, to); err != nil {
			return Note{}, err
		}
	}
	if old.File != "" {
		s.index[n.ID] = e
		if err := s.keep(); err != nil {
			return Note{}, err
		}
	}
	if old.File == "" || n.Body != old.Body {
		if err := shelf.Write(to, []byte(n.Body)); err != nil {
			return Note{}, err
		}
		e.Sum = shelf.Sum([]byte(n.Body))
		s.index[n.ID] = e
		if err := s.keep(); err != nil {
			return Note{}, err
		}
	}
	return s.load(n.ID)
}

func (s *Store) History(id string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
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
	s.mu.Lock()
	defer s.mu.Unlock()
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
