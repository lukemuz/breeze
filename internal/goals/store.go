package goals

import (
	"bufio"
	"bytes"
	"crypto/rand"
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
)

// ErrNotFound is returned for unknown goal IDs.
var ErrNotFound = errors.New("goal not found")

var idRe = regexp.MustCompile(`^g_[a-f0-9]{8,32}$`)

const maxRunLines = 400

// Store persists goals under dataDir/goals/<id>/{goal.json,notes.md,runs.jsonl}.
// Goal metadata is cached in memory and written through on every change.
type Store struct {
	mu    sync.RWMutex
	dir   string
	goals map[string]*Goal
	now   func() time.Time
}

// OpenStore loads all goals from disk.
func OpenStore(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, "goals")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, goals: map[string]*Goal{}, now: func() time.Time { return time.Now().UTC() }}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() || !idRe.MatchString(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name(), "goal.json"))
		if err != nil {
			continue
		}
		var g Goal
		if err := json.Unmarshal(b, &g); err != nil || g.ID != e.Name() {
			continue
		}
		g.applyDefaults()
		s.goals[g.ID] = &g
	}
	return s, nil
}

// Dir returns the goals root directory.
func (s *Store) Dir() string { return s.dir }

func newGoalID() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return "g_" + hex.EncodeToString(b[:])
}

func newRunID() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return "r_" + hex.EncodeToString(b[:])
}

func (s *Store) goalDir(id string) (string, error) {
	if !idRe.MatchString(id) {
		return "", fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return filepath.Join(s.dir, id), nil
}

// Create validates, assigns an ID and persists a new goal. The first run is
// scheduled immediately unless NextRunAt is already set.
func (s *Store) Create(g Goal) (Goal, error) {
	g.Title = strings.TrimSpace(g.Title)
	g.Objective = strings.TrimSpace(g.Objective)
	if g.Objective == "" {
		return Goal{}, errors.New("objective is required")
	}
	if g.Title == "" {
		g.Title = truncateRunes(g.Objective, 60)
	}
	if g.Status != "" && !g.Status.Valid() {
		return Goal{}, fmt.Errorf("invalid status %q", g.Status)
	}
	now := s.now()
	g.ID = newGoalID()
	g.CreatedAt = now
	g.UpdatedAt = now
	if g.CreatedBy == "" {
		g.CreatedBy = "user"
	}
	if g.NextRunAt.IsZero() {
		g.NextRunAt = now
	}
	g.applyDefaults()

	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.dir, g.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Goal{}, err
	}
	notes := filepath.Join(dir, "notes.md")
	if _, err := os.Stat(notes); errors.Is(err, os.ErrNotExist) {
		_ = os.WriteFile(notes, []byte("# Notes: "+g.Title+"\n"), 0o600)
	}
	if err := s.saveLocked(&g); err != nil {
		return Goal{}, err
	}
	cp := g
	s.goals[g.ID] = &cp
	return cloneGoal(&cp), nil
}

// Get returns a copy of one goal.
func (s *Store) Get(id string) (Goal, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	g, ok := s.goals[id]
	if !ok {
		return Goal{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return cloneGoal(g), nil
}

// List returns all goals, oldest first.
func (s *Store) List() []Goal {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Goal, 0, len(s.goals))
	for _, g := range s.goals {
		out = append(out, cloneGoal(g))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// Update applies fn to a copy of the goal and persists it if fn returns nil.
func (s *Store) Update(id string, fn func(*Goal) error) (Goal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.goals[id]
	if !ok {
		return Goal{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	next := cloneGoal(cur)
	if err := fn(&next); err != nil {
		return Goal{}, err
	}
	if !next.Status.Valid() {
		return Goal{}, fmt.Errorf("invalid status %q", next.Status)
	}
	next.ID = id
	next.UpdatedAt = s.now()
	next.applyDefaults()
	if err := s.saveLocked(&next); err != nil {
		return Goal{}, err
	}
	s.goals[id] = &next
	return cloneGoal(&next), nil
}

// Delete removes a goal and its files.
func (s *Store) Delete(id string) error {
	dir, err := s.goalDir(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.goals[id]; !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	delete(s.goals, id)
	return nil
}

// Notes returns the goal's notes.md.
func (s *Store) Notes(id string) (string, error) {
	dir, err := s.goalDir(id)
	if err != nil {
		return "", err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, err := os.ReadFile(filepath.Join(dir, "notes.md"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}

// SetNotes replaces notes.md.
func (s *Store) SetNotes(id, content string) error {
	dir, err := s.goalDir(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.goals[id]; !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return atomicWrite(filepath.Join(dir, "notes.md"), []byte(content))
}

// AppendNotes adds a dated section to notes.md.
func (s *Store) AppendNotes(id, heading, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	dir, err := s.goalDir(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.goals[id]; !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	p := filepath.Join(dir, "notes.md")
	cur, _ := os.ReadFile(p)
	var b strings.Builder
	b.WriteString(strings.TrimRight(string(cur), "\n"))
	b.WriteString("\n\n## ")
	b.WriteString(heading)
	b.WriteString("\n")
	b.WriteString(text)
	b.WriteString("\n")
	return atomicWrite(p, []byte(b.String()))
}

// AppendRun records a run in runs.jsonl, trimming old lines.
func (s *Store) AppendRun(rec RunRecord) error {
	dir, err := s.goalDir(rec.GoalID)
	if err != nil {
		return err
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.goals[rec.GoalID]; !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, rec.GoalID)
	}
	p := filepath.Join(dir, "runs.jsonl")
	existing, _ := os.ReadFile(p)
	lines := splitLines(existing)
	lines = append(lines, line)
	if len(lines) > maxRunLines {
		lines = lines[len(lines)-maxRunLines:]
	}
	return atomicWrite(p, append(bytes.Join(lines, []byte("\n")), '\n'))
}

// Runs returns up to limit most recent runs, oldest first.
func (s *Store) Runs(id string, limit int) ([]RunRecord, error) {
	dir, err := s.goalDir(id)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, err := os.ReadFile(filepath.Join(dir, "runs.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return []RunRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	lines := splitLines(b)
	if limit > 0 && len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	out := make([]RunRecord, 0, len(lines))
	for _, l := range lines {
		var r RunRecord
		if json.Unmarshal(l, &r) == nil {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *Store) saveLocked(g *Goal) error {
	dir := filepath.Join(s.dir, g.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(dir, "goal.json"), append(b, '\n'))
}

func splitLines(b []byte) [][]byte {
	var out [][]byte
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		l := bytes.TrimSpace(sc.Bytes())
		if len(l) > 0 {
			out = append(out, append([]byte(nil), l...))
		}
	}
	return out
}

func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func cloneGoal(g *Goal) Goal {
	cp := *g
	cp.Tools = append([]string(nil), g.Tools...)
	if g.LastRun != nil {
		lr := *g.LastRun
		lr.ToolCalls = append([]string(nil), g.LastRun.ToolCalls...)
		cp.LastRun = &lr
	}
	return cp
}

func truncateRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}
