// Package shelf keeps notes and pages as ordinary files in ordinary folders,
// so that people can open, move, rename and back them up in any app.
package shelf

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/lukemuz/breeze/internal/localfile"
)

// Shelf is the directory that holds everything, with one directory per folder.
type Shelf struct {
	Root string

	// title names a folder. Its key never changes, but its title may.
	title func(folder string) string
	mu    sync.Mutex
	path  string
	dirs  map[string]string // folder key to directory name
}

// Open uses root for the files. dataDir only remembers which directory belongs
// to which folder.
func Open(root, dataDir string, title func(folder string) string) (*Shelf, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{dataDir, root} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	s := &Shelf{Root: root, title: title, path: filepath.Join(dataDir, "folders.json"), dirs: map[string]string{}}
	if err := localfile.Read(s.path, &s.dirs); err != nil && !errors.Is(err, os.ErrNotExist) || s.dirs == nil {
		return nil, errors.New("cannot read folders.json")
	}
	return s, nil
}

// Name turns a title into a file name that works on every system.
func Name(title string) string {
	name := strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, title)
	name = strings.Join(strings.Fields(name), " ")
	for len(name) > 120 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if name = strings.Trim(name, ". "); name == "" {
		return "Untitled"
	}
	return name
}

// Visible leaves out hidden files, and the ones apps make while they save.
func Visible(name string) bool {
	return !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "~$") && !strings.HasSuffix(name, "~")
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, os.ErrNotExist)
}

// Free picks a name for title that no other file in dir has with any of the
// extensions. current is the name it has there now, if any.
func Free(dir, title, current string, extensions ...string) string {
	base := Name(title)
	for n := 1; ; n++ {
		try := base
		if n > 1 {
			try += " " + strconv.Itoa(n)
		}
		if current != "" && strings.EqualFold(try, current) ||
			!slices.ContainsFunc(extensions, func(ext string) bool { return exists(filepath.Join(dir, try+ext)) }) {
			return try
		}
	}
}

// Same returns the name, without its extension, of a file with this title and
// content that nothing uses yet. A copy that was interrupted, or another
// installation, may have left it.
func (s *Shelf) Same(folder, title, extension string, content []byte, used func(file string) bool) string {
	files := s.Files(folder, extension)
	// "Trip" before "Trip 2" before "Trip 10", the order Free hands them out.
	slices.SortStableFunc(files, func(a, b string) int { return len(a) - len(b) })
	for _, f := range files {
		base := strings.TrimSuffix(f, extension)
		number, numbered := strings.CutPrefix(base, Name(title)+" ")
		if _, err := strconv.Atoi(number); base != Name(title) && (!numbered || err != nil) || used(f) {
			continue
		}
		if raw, err := os.ReadFile(filepath.Join(s.Dir(folder), f)); err == nil && bytes.Equal(raw, content) {
			return base
		}
	}
	return ""
}

func (s *Shelf) titleOf(folder string) string {
	if s.title != nil {
		if t := s.title(folder); t != "" {
			return t
		}
	}
	return folder
}

func (s *Shelf) taken(dir, by string) bool {
	for folder, d := range s.dirs {
		if folder != by && strings.EqualFold(d, dir) {
			return true
		}
	}
	return false
}

// pick finds a directory name for a folder. A directory the user made with the
// same name is that folder.
func (s *Shelf) pick(folder, title string) string {
	base := Name(title)
	for n := 1; ; n++ {
		try := base
		if n > 1 {
			try += " " + strconv.Itoa(n)
		}
		info, err := os.Lstat(filepath.Join(s.Root, try))
		if !s.taken(try, folder) && (errors.Is(err, os.ErrNotExist) || err == nil && info.IsDir()) {
			return try
		}
	}
}

func (s *Shelf) dir(folder string) string {
	if folder == "" {
		return s.Root
	}
	d, ok := s.dirs[folder]
	if !ok {
		d = s.pick(folder, s.titleOf(folder))
	}
	return filepath.Join(s.Root, d)
}

// Dir is where a folder keeps its files. It may not exist yet.
func (s *Shelf) Dir(folder string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dir(folder)
}

// Ensure returns a folder's directory and makes it if necessary.
func (s *Shelf) Ensure(folder string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := s.dir(folder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return "", errors.New("cannot use " + filepath.Base(dir) + ", because it is not a folder")
	}
	if _, ok := s.dirs[folder]; ok || folder == "" {
		return dir, nil
	}
	s.dirs[folder] = filepath.Base(dir)
	return dir, localfile.Save(s.path, s.dirs)
}

// Rename follows a new folder title. A folder without a directory needs none.
func (s *Shelf) Rename(folder, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.dirs[folder]
	if !ok || old == Name(title) {
		return nil
	}
	base := Name(title)
	if !strings.EqualFold(old, base) {
		base = Free(s.Root, title, old, "")
	}
	if err := os.Rename(filepath.Join(s.Root, old), filepath.Join(s.Root, base)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.dirs[folder] = base
	return localfile.Save(s.path, s.dirs)
}

func (s *Shelf) key(dir string) string {
	for folder, d := range s.dirs {
		if d == dir {
			return folder
		}
	}
	return dir
}

// Folder is the folder that a directory belongs to.
func (s *Shelf) Folder(dir string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key(dir)
}

// Folders lists the folders that have a directory, including new ones the user
// made. Those are known by their name.
func (s *Shelf) Folders() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, _ := os.ReadDir(s.Root)
	out := []string{}
	for _, d := range entries {
		if d.IsDir() && Visible(d.Name()) && !strings.ContainsAny(d.Name(), "\r\n") && len(d.Name()) <= 120 {
			out = append(out, s.key(d.Name()))
		}
	}
	return out
}

// Moved reports that the directory of folder now has another name, which the
// user gave it. It is called when a file from folder turns up in found.
func (s *Shelf) Moved(folder, found string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.dirs[folder]
	if _, known := s.dirs[found]; !ok || known || found == "" || exists(filepath.Join(s.Root, old)) {
		return false
	}
	s.dirs[folder] = found
	return localfile.Save(s.path, s.dirs) == nil
}

// Files lists the regular files of a folder that have the extension.
func (s *Shelf) Files(folder, extension string) []string {
	entries, _ := os.ReadDir(s.Dir(folder))
	out := []string{}
	for _, f := range entries {
		if f.Type().IsRegular() && Visible(f.Name()) && filepath.Ext(f.Name()) == extension {
			out = append(out, f.Name())
		}
	}
	return out
}

// Sum identifies a file by what it says, so that it can be found again after
// the user moves or renames it.
func Sum(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Write replaces a file in one step.
func Write(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".breeze-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if info, statErr := os.Stat(path); err == nil && statErr == nil {
		err = f.Chmod(info.Mode().Perm())
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Short writes a path the way people do, with ~ for their home directory.
func Short(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Base(path)
	}
	rel, err := filepath.Rel(home, path)
	if err != nil || !filepath.IsLocal(rel) {
		return filepath.ToSlash(path)
	}
	if rel == "." {
		return "~"
	}
	return "~/" + filepath.ToSlash(rel)
}
