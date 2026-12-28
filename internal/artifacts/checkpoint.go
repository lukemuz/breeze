package artifacts

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/lukemuz/breeze/internal/shelf"
)

// keepCheckpoints is how many earlier states of an artifact stay on disk.
const keepCheckpoints = 20

var validCheckpoint = regexp.MustCompile(`^[0-9]{19}$`)

// checkpoint is an artifact as it was. Data is nil if none was saved.
type checkpoint struct {
	HTML string `json:"html"`
	Meta []byte `json:"meta"`
	Data []byte `json:"data"`
}

func (s *Store) history(slug string) string {
	return filepath.Join(s.dir, ".history", slug)
}

// optional reads a file that may be missing.
func optional(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

// Checkpoint keeps the current state of an artifact so that a change can be
// undone. It returns "" if there is no such artifact yet.
func (s *Store) Checkpoint(slug string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checkpoint(slug)
}

func (s *Store) checkpoint(slug string) (string, error) {
	htmlPath, metaPath, dataPath, err := s.paths(slug)
	if err != nil {
		return "", err
	}
	html, err := os.ReadFile(htmlPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	c := checkpoint{HTML: string(html)}
	if err == nil {
		c.Meta, err = optional(metaPath)
	}
	if err == nil {
		c.Data, err = optional(dataPath)
	}
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	dir := s.history(slug)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	id := fmt.Sprintf("%019d", time.Now().UnixNano())
	if err := atomicWrite(filepath.Join(dir, id), raw); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir) // Sorted by name, so oldest first.
	if err != nil {
		return "", err
	}
	entries = slices.DeleteFunc(entries, func(e os.DirEntry) bool { return !validCheckpoint.MatchString(e.Name()) })
	for _, old := range entries[:max(0, len(entries)-keepCheckpoints)] {
		_ = os.Remove(filepath.Join(dir, old.Name()))
	}
	return id, nil
}

// Revision identifies the current html or data of an artifact.
func (s *Store) Revision(slug, surface string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revision(slug, surface)
}

func (s *Store) revision(slug, surface string) (string, error) {
	path, _, data, err := s.paths(slug)
	if err != nil {
		return "", err
	}
	if surface == "data" {
		path = data
	}
	raw, err := optional(path)
	return fmt.Sprintf("%x", sha256.Sum256(raw)), err
}

// Revert takes back one change to an artifact's html or data and leaves the
// other alone. Without a checkpoint the change created the artifact, so it
// is removed.
func (s *Store) Revert(slug, surface, id, revision string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _, dataPath, err := s.paths(slug)
	if err != nil {
		return err
	}
	current, err := s.revision(slug, surface)
	if err != nil {
		return err
	}
	if current != revision {
		return errors.New("this artifact changed since. Open it to step back to an earlier version")
	}
	if id == "" {
		// Keep a copy on disk, because it may hold data entered since.
		if _, err := s.checkpoint(slug); err != nil {
			return err
		}
		return s.remove(slug)
	}
	if !validCheckpoint.MatchString(id) {
		return errors.New("unknown artifact version")
	}
	var old checkpoint
	raw, err := optional(filepath.Join(s.history(slug), id))
	if err == nil && raw == nil {
		return errors.New("the earlier version is no longer kept")
	}
	if err == nil {
		err = json.Unmarshal(raw, &old)
	}
	if err != nil {
		return err
	}
	if surface == "data" {
		if old.Data == nil {
			old.Data = []byte("{}")
		}
		return s.replace(slug, dataPath, old.Data)
	}
	if err := s.writeHTML(slug, old.HTML); err != nil {
		return err
	}
	if len(bytes.TrimSpace(old.Meta)) == 0 {
		return nil
	}
	// The file keeps its place, and gets back the title it had.
	now, ok := s.meta(slug)
	var was Meta
	if err := json.Unmarshal(old.Meta, &was); err != nil || !ok {
		return err
	}
	title := cmp.Or(was.Title, now.Title)
	was.Slug, was.Title, was.Folder, was.File, was.Sum = slug, now.Title, now.Folder, now.File, shelf.Sum([]byte(old.HTML))
	if was, err = s.settle(was, title, now.Folder); err != nil {
		return err
	}
	return s.writeMeta(was)
}
