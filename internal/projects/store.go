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
	Color   string   `json:"color,omitempty"`
	Root    string   `json:"root,omitempty"`
	Pinned  bool     `json:"pinned,omitempty"`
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
	if saved[p.ID].Version != p.Version {
		return Project{}, ErrConflict
	}
	p.Version++
	saved[p.ID] = p
	return p, localfile.Save(s.path, saved)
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
		list = append(list, p)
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
	return p, nil
}
