package artifacts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/shelf"
)

// Every version of an artifact is an ordinary HTML file, for example
// versions/trip/0003.html, so that it can be read and copied without Breeze.
// The file's time is when that version was saved. The newest one always
// matches the artifact itself.

// keepVersions is how many versions of one artifact stay on disk.
const keepVersions = 200

// Version is one state of an artifact's HTML.
type Version struct {
	ID int    `json:"id"`
	At string `json:"at"`
}

func (s *Store) versionDir(slug string) string {
	return filepath.Join(s.dir, "versions", slug)
}

func (s *Store) versionPath(slug string, id int) string {
	return filepath.Join(s.versionDir(slug), fmt.Sprintf("%04d.html", id))
}

// Versions lists every kept version, oldest first.
func (s *Store) Versions(slug string) ([]Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.keepVersion(slug); err != nil {
		return nil, err
	}
	return s.versions(slug)
}

func (s *Store) versions(slug string) ([]Version, error) {
	entries, err := os.ReadDir(s.versionDir(slug)) // Sorted by name.
	if errors.Is(err, os.ErrNotExist) {
		return []Version{}, nil
	}
	out := []Version{}
	for _, e := range entries {
		id, idErr := strconv.Atoi(strings.TrimSuffix(e.Name(), ".html"))
		if idErr != nil || id < 1 || filepath.Base(s.versionPath(slug, id)) != e.Name() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, Version{ID: id, At: info.ModTime().UTC().Format(time.RFC3339)})
	}
	return out, err
}

// Version returns the HTML of one version.
func (s *Store) Version(slug string, id int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version(slug, id)
}

func (s *Store) version(slug string, id int) (string, error) {
	if _, _, _, err := s.paths(slug); err != nil {
		return "", err
	}
	raw, err := os.ReadFile(s.versionPath(slug, id))
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("this version is no longer kept")
	}
	return string(raw), err
}

// Restore makes an earlier version current again. It becomes the newest
// version, so nothing after it is lost.
func (s *Store) Restore(slug string, id int) (Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	html, err := s.version(slug, id)
	if err != nil {
		return Artifact{}, err
	}
	return s.put(Meta{Slug: slug}, html)
}

// keepVersion records the artifact as it is now, unless its newest version
// already matches. It runs before and after each change, so an edit made
// outside Breeze becomes a version of its own.
func (s *Store) keepVersion(slug string) error {
	path, _, _, err := s.paths(slug)
	if err != nil {
		return err
	}
	html, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	kept, err := s.versions(slug)
	if err != nil {
		return err
	}
	next := 1
	if len(kept) > 0 {
		next = kept[len(kept)-1].ID + 1
		last, err := s.version(slug, next-1)
		if err != nil {
			return err
		}
		if last == string(html) {
			return nil
		}
	} else if old, err := optional(s.old(slug, page+".previous")); err != nil {
		return err
	} else if old != nil {
		// Earlier releases kept one previous version next to the artifact.
		at := info.ModTime()
		if i, err := os.Stat(s.old(slug, page+".previous")); err == nil {
			at = i.ModTime()
		}
		if err := s.writeVersion(slug, next, old, at); err != nil {
			return err
		}
		next++
	}
	if err := s.writeVersion(slug, next, html, info.ModTime()); err != nil {
		return err
	}
	_ = os.Remove(s.old(slug, page+".previous"))
	for _, old := range kept[:max(0, len(kept)+1-keepVersions)] {
		_ = os.Remove(s.versionPath(slug, old.ID))
	}
	return nil
}

func (s *Store) writeVersion(slug string, id int, html []byte, at time.Time) error {
	if err := os.MkdirAll(s.versionDir(slug), 0o700); err != nil {
		return err
	}
	path := s.versionPath(slug, id)
	if err := atomicWrite(path, html); err != nil {
		return err
	}
	return os.Chtimes(path, at, at)
}

// writeHTML replaces an artifact's HTML and keeps what was there.
func (s *Store) writeHTML(slug, html string) error {
	path, _, _, err := s.paths(slug)
	if err != nil {
		return err
	}
	if err := s.keepVersion(slug); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if old, err := os.ReadFile(path); err == nil && string(old) == html {
		return nil
	}
	if err := shelf.Write(path, []byte(html)); err != nil {
		return err
	}
	return s.keepVersion(slug)
}

// Edit replaces one passage of an artifact's HTML.
type Edit struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

// Apply makes every edit, or none.
func Apply(html string, edits []Edit) (string, error) {
	if len(edits) == 0 {
		return "", errors.New("give at least one edit")
	}
	for i, e := range edits {
		if n := strings.Count(html, e.Before); e.Before == "" || n != 1 {
			return "", fmt.Errorf("edit %d: its text to replace must occur exactly once, not %d times. Nothing was changed. Read the current text and try again", i+1, n)
		}
		html = strings.Replace(html, e.Before, e.After, 1)
	}
	return html, nil
}
