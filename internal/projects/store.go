// Package projects stores display preferences for immutable membership keys.
package projects

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/localfile"
)

type Project struct {
	Parent string `json:"parent,omitempty"`
	Subdir string `json:"subdir,omitempty"`
	Closed bool   `json:"closed,omitempty"`
	Color  string `json:"color,omitempty"`
	Root   string `json:"root,omitempty"`
	Pinned bool   `json:"pinned,omitempty"`
	// Auto is whether new chats here work without asking. A project inside a
	// folder follows it, unless the user chose something else there.
	Auto    *bool    `json:"auto,omitempty"`
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Title   string   `json:"title"`
	Apps    []string `json:"apps"`
	Version int      `json:"version"`
}

var (
	ErrConflict = errors.New("This folder changed. Open it again before editing.")
	ErrInvalid  = errors.New("Choose a short folder name")
)

type Store struct {
	mu   sync.Mutex
	path string
}

func Open(dir string) *Store { return &Store{path: filepath.Join(dir, "projects.json")} }

func (s *Store) load() (map[string]Project, error) {
	saved := map[string]Project{}
	if err := localfile.Read(s.path, &saved); err != nil && !errors.Is(err, os.ErrNotExist) || saved == nil {
		return nil, errors.New("cannot read projects.json")
	}
	return saved, nil
}

func (s *Store) Save(p Project) (Project, error) {
	switch p.Color {
	case "", "Honey", "Peach", "Rose", "Lilac", "Sky", "Mint":
	default:
		return Project{}, errors.New("choose a folder color")
	}
	p.Name = strings.TrimSpace(p.Name)
	p.Title = strings.TrimSpace(p.Title)
	if p.Name == "" || p.Title == "" || len(p.Name) > 120 || len(p.Title) > 120 || strings.ContainsAny(p.Name+p.Title, "\r\n") || len(p.Apps) > 100 {
		return Project{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	saved, err := s.load()
	if err != nil {
		return Project{}, err
	}
	p.ID = briefing.Key("project", p.Name)
	prev := saved[p.ID]
	if prev.Version != p.Version || p.Parent != prev.Parent || p.Subdir != prev.Subdir {
		return Project{}, ErrConflict
	}
	if p.Parent != "" {
		// Child access always derives from the parent, never from a saved absolute path.
		p.Root = ""
	} else if p.Root != "" && prev.Root != "" && prev.Root != p.Root {
		return Project{}, ErrConflict
	}
	// Only SetAuto changes this. A directory linked later starts over.
	if p.Auto = prev.Auto; p.Parent == "" && p.Root == "" {
		p.Auto = nil
	}
	p.Version++
	saved[p.ID] = p
	return resolve(saved, p), localfile.Save(s.path, saved)
}

// SetAuto chooses whether new chats in a linked folder work without asking.
func (s *Store) SetAuto(name string, auto bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	saved, err := s.load()
	if err != nil {
		return err
	}
	p, ok := saved[briefing.Key("project", name)]
	if !ok || p.Name != name || resolve(saved, p).Root == "" {
		return errors.New("choose a linked folder")
	}
	// The same choice as the folder around it means following that.
	p.Auto = nil
	if now := resolve(saved, p).Auto; auto != (now != nil && *now) {
		p.Auto = &auto
	}
	saved[p.ID] = p
	return localfile.Save(s.path, saved)
}

// List joins display preferences to names derived from visible members.
// Only the local UI includes saved projects without visible members.
func (s *Store) List(names []string, includeEmpty bool) ([]Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	saved, err := s.load()
	if err != nil {
		return nil, err
	}
	visible := map[string]Project{}
	if includeEmpty {
		visible = saved
	}
	for _, name := range names {
		if name == "" {
			continue
		}
		id := briefing.Key("project", name)
		p, ok := saved[id]
		if !ok || p.Name != name {
			p = Project{ID: id, Name: name, Title: name}
		}
		visible[id] = p
	}
	list := make([]Project, 0, len(visible))
	for _, p := range visible {
		list = append(list, resolve(saved, p))
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, nil
}

func (s *Store) Get(name string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.load()
	if err != nil {
		return Project{}, err
	}
	p, ok := all[briefing.Key("project", name)]
	if !ok || name == "" || p.Name != name {
		return Project{}, os.ErrNotExist
	}
	return resolve(all, p), nil
}

// resolve computes a child's path on read so unlinking a parent immediately
// revokes the entire subtree, without losing any chats or notes.
func resolve(all map[string]Project, p Project) Project {
	if p.Parent == "" {
		return p
	}
	p.Root = ""
	cur := p
	var parts []string
	for cur.Parent != "" {
		if len(parts) >= len(all) || !filepath.IsLocal(cur.Subdir) || filepath.Base(cur.Subdir) != cur.Subdir || strings.HasPrefix(cur.Subdir, ".") {
			return p
		}
		parts = append(parts, cur.Subdir)
		cur = all[briefing.Key("project", cur.Parent)]
		if p.Auto == nil {
			p.Auto = cur.Auto
		}
	}
	if cur.Root == "" {
		p.Auto = nil
	} else {
		p.Root = cur.Root
		for i := len(parts) - 1; i >= 0; i-- {
			p.Root = filepath.Join(p.Root, parts[i])
		}
	}
	return p
}

// WorkIn materializes only the selected branch. Existing names and membership
// survive display renames and closing a project in the sidebar.
func (s *Store) WorkIn(parent, root, path string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.load()
	if err != nil {
		return Project{}, err
	}
	p := all[briefing.Key("project", parent)]
	if root == "" || resolve(all, p).Root != root {
		return Project{}, ErrConflict
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if !filepath.IsLocal(part) || filepath.Base(part) != part || strings.HasPrefix(part, ".") ||
			strings.ContainsAny(part, "\r\n") || len(part) > 120 || strings.TrimSpace(part) == "" {
			return Project{}, ErrInvalid
		}
		name := "subfolder-" + briefing.Key(p.ID, part)
		id := briefing.Key("project", name)
		child, ok := all[id]
		if !ok {
			child = Project{ID: id, Name: name, Parent: p.Name, Subdir: part, Title: part, Color: p.Color}
		} else if child.Parent != p.Name || child.Subdir != part {
			return Project{}, ErrConflict
		}
		if !ok || child.Closed {
			child.Closed = false
			child.Version++
			all[id] = child
		}
		p = child
	}
	return resolve(all, p), localfile.Save(s.path, all)
}

// DisplayPath names only the current branch, without exposing absolute paths.
func (s *Store) DisplayPath(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.load()
	if err != nil {
		return name
	}
	title := ""
	for i := 0; i < len(all) && name != ""; i++ {
		p, ok := all[briefing.Key("project", name)]
		if !ok {
			break
		}
		if title != "" {
			title = " / " + title
		}
		title = p.Title + title
		name = p.Parent
	}
	if title == "" {
		return name
	}
	return title
}
