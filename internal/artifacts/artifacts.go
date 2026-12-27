package artifacts

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/shelf"
)

//go:embed tasks.html
var sharedTasks string

// Meta describes one living HTML artifact. The page itself is an ordinary file
// in the user's folders, with its data next to it.
type Meta struct {
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	Pinned        bool   `json:"pinned"`
	RefreshPrompt string `json:"refresh_prompt"`
	UpdatedAt     string `json:"updated_at"`
	// Chat is where Breeze last worked on it.
	Chat string `json:"chat,omitempty"`
	// Folder is where the file is.
	Folder string `json:"folder,omitempty"`
	// File is its name there.
	File string `json:"file,omitempty"`
	// Sum is the page's checksum when Breeze last saw it.
	Sum string `json:"sum,omitempty"`
}

const page, state = ".html", ".json"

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

// Store keeps pages in the user's folders. What Breeze knows about them, and
// their earlier versions, are in its private storage.
type Store struct {
	mu    sync.Mutex
	dir   string
	files *shelf.Shelf
}

// Open seeds helpful starter artifacts the first time. folderOf tells where a
// chat is kept, for pages that earlier versions of Breeze stored by chat.
func Open(dataDir string, files *shelf.Shelf, folderOf func(chat string) string) (*Store, error) {
	dir := filepath.Join(dataDir, "artifacts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, files: files}
	moved := filepath.Join(dir, ".moved")
	if _, err := os.Stat(moved); errors.Is(err, os.ErrNotExist) {
		if err := s.adopt(folderOf); err != nil {
			return nil, err
		}
		if err := os.WriteFile(moved, []byte("Pages are in "+files.Root+"\n"), 0o600); err != nil {
			return nil, err
		}
	}
	// Seed starters only once: deleting them should not bring them back.
	marker := filepath.Join(dir, ".seeded")
	_, markerErr := os.Stat(marker)
	metas, err := s.metas()
	if err != nil {
		return nil, err
	}
	if len(metas) == 0 && errors.Is(markerErr, os.ErrNotExist) {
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

// adopt copies the pages of earlier versions, which kept them in Breeze's
// private storage. The originals stay where they are.
func (s *Store) adopt(folderOf func(chat string) string) error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, f := range entries {
		slug, ok := strings.CutSuffix(f.Name(), page)
		if !ok || !slugRe.MatchString(slug) || !f.Type().IsRegular() {
			continue
		}
		m, known := s.meta(slug)
		if known && m.File != "" {
			continue // An interrupted move got this far.
		}
		html, err := os.ReadFile(filepath.Join(s.dir, f.Name()))
		if err != nil {
			return err
		}
		info, err := f.Info()
		if err != nil {
			return err
		}
		m.Slug, m.Title = slug, cmp.Or(m.Title, slug)
		m.UpdatedAt = cmp.Or(m.UpdatedAt, info.ModTime().UTC().Format(time.RFC3339))
		if m.Chat != "" && folderOf != nil {
			m.Folder = folderOf(m.Chat)
		}
		dir, err := s.files.Ensure(m.Folder)
		if err != nil {
			return err
		}
		// The same page may be there already, from a copy that was interrupted or
		// from another installation. What it saved since then is kept.
		base := s.files.Same(m.Folder, m.Title, page, html, func(file string) bool { return s.kept(m.Folder, file) })
		same := base != ""
		if !same {
			base = shelf.Free(dir, m.Title, "", page, state)
		}
		m.File, m.Sum = base+page, shelf.Sum(html)
		data, err := optional(s.old(slug, ".data.json"))
		if err == nil && data != nil && !(same && isFile(filepath.Join(dir, base+state))) {
			err = shelf.Write(filepath.Join(dir, base+state), data)
		}
		if err == nil && !same {
			err = shelf.Write(filepath.Join(dir, m.File), html)
		}
		if err == nil {
			err = os.Chtimes(filepath.Join(dir, m.File), info.ModTime(), info.ModTime())
		}
		if err == nil {
			err = s.writeMeta(m)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// kept reports whether a page in the index already uses this file.
func (s *Store) kept(folder, file string) bool {
	metas, _ := s.metas()
	return slices.ContainsFunc(metas, func(m Meta) bool { return m.Folder == folder && m.File == file })
}

// old names a file next to the metadata in Breeze's private storage.
func (s *Store) old(slug, suffix string) string { return filepath.Join(s.dir, slug+suffix) }

// Starter artifacts as earlier versions shipped them.
var oldStarters = map[string]bool{
	"74b8ffa0611ec720477587fa69d977bf40c37fcc6876c4ed80b0a7dfc48eff26": true,
	"a96bc9ab98bc741d043f6cc90c71b290e5f6c6d929906870a2a43a3f19a384fa": true,
}

// renewStarter brings a starter artifact nobody has changed up to date.
func (s *Store) renewStarter(slug, html string) {
	m, ok := s.meta(slug)
	if !ok {
		return
	}
	path, _ := s.place(m)
	old, err := os.ReadFile(path)
	if err == nil && oldStarters[shelf.Sum(old)] && shelf.Write(path, []byte(html)) == nil {
		m.Sum = shelf.Sum([]byte(html))
		_ = s.writeMeta(m)
	}
}

// meta reads what Breeze knows about an artifact.
func (s *Store) meta(slug string) (Meta, bool) {
	var m Meta
	if !slugRe.MatchString(slug) {
		return m, false
	}
	b, err := os.ReadFile(s.old(slug, ".meta.json"))
	if err != nil || json.Unmarshal(b, &m) != nil {
		return Meta{}, false
	}
	m.Slug, m.Title = slug, cmp.Or(m.Title, slug)
	return m, true
}

func (s *Store) metas() ([]Meta, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var out []Meta
	for _, f := range entries {
		slug, ok := strings.CutSuffix(f.Name(), ".meta.json")
		if m, known := s.meta(slug); ok && known && m.File != "" {
			out = append(out, m)
		}
	}
	return out, nil
}

// place is where a page and its data are.
func (s *Store) place(m Meta) (html, data string) {
	dir := s.files.Dir(m.Folder)
	return filepath.Join(dir, m.File), filepath.Join(dir, strings.TrimSuffix(m.File, page)+state)
}

// paths finds an artifact, also after the user moved or renamed its file.
func (s *Store) paths(slug string) (htmlPath, metaPath, dataPath string, err error) {
	if !slugRe.MatchString(slug) {
		return "", "", "", fmt.Errorf("invalid artifact slug %q", slug)
	}
	m, ok := s.meta(slug)
	if ok && m.File != "" {
		htmlPath, dataPath = s.place(m)
		if _, err := os.Lstat(htmlPath); errors.Is(err, os.ErrNotExist) {
			if err := s.catchUp(); err != nil {
				return "", "", "", err
			}
			m, _ = s.meta(slug)
			htmlPath, dataPath = s.place(m)
		}
		return htmlPath, s.old(slug, ".meta.json"), dataPath, nil
	}
	// There is none, and no file has these names either.
	return s.old(slug, ".none"), s.old(slug, ".meta.json"), s.old(slug, ".none.json"), nil
}

const maxFoundPage = 4 << 20

// catchUp matches the records to the files. A page that appears in a folder
// becomes an artifact, so files made in other apps open in Breeze too.
func (s *Store) catchUp() error {
	metas, err := s.metas()
	if err != nil {
		return err
	}
	type place struct{ folder, file string }
	known := map[place]bool{}
	var missing []Meta
	for _, m := range metas {
		known[place{m.Folder, m.File}] = true
		if html, _ := s.place(m); !isFile(html) {
			missing = append(missing, m)
		}
	}
	for _, folder := range append([]string{""}, s.files.Folders()...) {
		for _, file := range s.files.Files(folder, page) {
			if known[place{folder, file}] {
				continue
			}
			path := filepath.Join(s.files.Dir(folder), file)
			info, err := os.Stat(path)
			if err != nil || info.Size() > maxFoundPage {
				continue
			}
			html, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			title := strings.TrimSuffix(file, page)
			at := slices.IndexFunc(missing, func(m Meta) bool { return m.Sum == shelf.Sum(html) })
			var m Meta
			if at < 0 {
				m = Meta{Slug: s.unused(title), Title: title, UpdatedAt: info.ModTime().UTC().Format(time.RFC3339), Sum: shelf.Sum(html)}
			} else {
				m = missing[at]
				missing = slices.Delete(missing, at, at+1)
				if m.File != file {
					m.Title = title
				}
				// Its data goes along, unless the user already moved that.
				_, from := s.place(m)
				to := filepath.Join(s.files.Dir(folder), title+state)
				if isFile(from) && !isFile(to) {
					if err := os.Rename(from, to); err != nil {
						return err
					}
				}
			}
			m.Folder, m.File = folder, file
			if err := s.writeMeta(m); err != nil {
				return err
			}
		}
	}
	return nil
}

func isFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// unused finds a slug for a page that has none yet.
func (s *Store) unused(title string) string {
	slug := SanitizeSlug(title)
	for n := 2; ; n++ {
		if _, taken := s.meta(slug); !taken {
			return slug
		}
		slug = strings.TrimRight(SanitizeSlug(title)[:min(55, len(SanitizeSlug(title)))], "-") + "-" + strconv.Itoa(n)
	}
}

// settle gives the files the name and folder their record should have.
func (s *Store) settle(m Meta, title, folder string) (Meta, error) {
	if m.File != "" && m.Title == title && m.Folder == folder {
		return m, nil
	}
	dir, err := s.files.Ensure(folder)
	if err != nil {
		return m, err
	}
	html, data := s.place(m)
	had, current := m.File != "", ""
	if had && m.Folder == folder {
		current = strings.TrimSuffix(m.File, page)
	}
	m.Title, m.Folder, m.File = title, folder, shelf.Free(dir, title, current, page, state)+page
	toHTML, toData := s.place(m)
	if had {
		for from, to := range map[string]string{html: toHTML, data: toData} {
			if err := os.Rename(from, to); err != nil && !errors.Is(err, os.ErrNotExist) {
				return m, err
			}
		}
	}
	return m, s.writeMeta(m)
}

// List returns metadata for all artifacts (pinned first, then newest updated).
func (s *Store) List() ([]Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.catchUp(); err != nil {
		return nil, err
	}
	all, err := s.metas()
	if err != nil {
		return nil, err
	}
	out := []Meta{}
	for _, m := range all {
		if html, _ := s.place(m); isFile(html) {
			m.Sum = ""
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out, nil
}

// Get loads one artifact's metadata and HTML.
func (s *Store) Get(slug string) (Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	htmlPath, _, _, err := s.paths(slug)
	if err != nil {
		return Artifact{}, err
	}
	b, err := os.ReadFile(htmlPath)
	if err != nil {
		return Artifact{}, err
	}
	m, _ := s.meta(slug)
	if sum := shelf.Sum(b); sum != m.Sum {
		m.Sum = sum
		if err := s.writeMeta(m); err != nil {
			return Artifact{}, err
		}
	}
	m.Sum = ""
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
	if _, _, _, err := s.paths(slug); err != nil {
		return Artifact{}, err
	}
	now := Meta{Slug: slug, Folder: meta.Folder, Pinned: meta.Pinned}
	// Preserve existing metadata fields if updating HTML only.
	if existing, ok := s.meta(slug); ok && existing.File != "" {
		now = existing
	}
	title := cmp.Or(meta.Title, now.Title, slug)
	now.Description = cmp.Or(meta.Description, now.Description)
	now.RefreshPrompt = cmp.Or(meta.RefreshPrompt, now.RefreshPrompt)
	now.Chat = cmp.Or(meta.Chat, now.Chat)
	now, err := s.settle(now, title, now.Folder)
	if err != nil {
		return Artifact{}, err
	}
	if err := s.writeHTML(slug, html); err != nil {
		return Artifact{}, err
	}
	now.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	now.Sum = shelf.Sum([]byte(html))
	err = s.writeMeta(now)
	now.Sum = ""
	return Artifact{Meta: now, HTML: html}, err
}

// RekeyChat keeps artifacts with their original conversation when the
// default chat is archived and its name becomes available for reuse.
func (s *Store) RekeyChat(from, to string) error {
	return s.ofChat(from, func(m Meta) error {
		m.Chat = to
		return s.writeMeta(m)
	})
}

// DetachChat keeps the artifacts of a chat that is deleted in its folder.
func (s *Store) DetachChat(from, folder string) error {
	return s.ofChat(from, func(m Meta) error {
		m.Chat = ""
		m, err := s.settle(m, m.Title, cmp.Or(m.Folder, folder))
		if err != nil {
			return err
		}
		return s.writeMeta(m)
	})
}

// FileChat moves what a chat made outside any folder along with the chat.
func (s *Store) FileChat(chat, folder string) error {
	return s.ofChat(chat, func(m Meta) error {
		_, err := s.settle(m, m.Title, cmp.Or(m.Folder, folder))
		return err
	})
}

func (s *Store) ofChat(chat string, change func(Meta) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	metas, err := s.metas()
	if err != nil {
		return err
	}
	for _, m := range metas {
		if m.Chat == chat {
			if err := change(m); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) writeMeta(m Meta) error {
	mb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(s.old(m.Slug, ".meta.json"), append(mb, '\n'))
}

// SetPinned toggles sidebar pinning on an artifact.
func (s *Store) SetPinned(slug string, pinned bool) (Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.meta(slug)
	if !ok || m.File == "" {
		return Meta{}, errors.New("this page is gone")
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
	// Earlier versions of Breeze kept the page here too.
	for _, p := range []string{htmlPath, metaPath, dataPath, s.old(slug, page), s.old(slug, page+".previous"), s.old(slug, ".data.json"), s.old(slug, ".data.json.previous")} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return os.RemoveAll(s.versionDir(slug))
}

// GetData returns the optional persisted JSON blob for an interactive HTML artifact.
func (s *Store) GetData(slug string) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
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
	s.mu.Lock()
	defer s.mu.Unlock()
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
	html, _, dataPath, err := s.paths(slug)
	if err != nil {
		return err
	}
	if !isFile(html) {
		return errors.New("this page is gone")
	}
	if !json.Valid(raw) {
		return errors.New("artifact data must be valid JSON")
	}
	if _, err := os.Stat(dataPath); errors.Is(err, os.ErrNotExist) {
		if err := shelf.Write(dataPath, []byte("{}")); err != nil {
			return err
		}
	}
	return s.replace(slug, dataPath, raw)
}

// replace keeps one previous copy of the app data. UndoData swaps the two, so
// going back can itself be undone.
func (s *Store) replace(slug, path string, data []byte) error {
	old, err := os.ReadFile(path)
	if err == nil {
		if bytes.Equal(old, data) {
			return nil
		}
		if err = atomicWrite(s.old(slug, ".data.json.previous"), old); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return shelf.Write(path, data)
}

// UndoData puts back the app data from before its last change.
func (s *Store) UndoData(slug string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _, path, err := s.paths(slug)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(s.old(slug, ".data.json.previous"))
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("no earlier data available")
	}
	if err != nil {
		return err
	}
	return s.replace(slug, path, old)
}

func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
