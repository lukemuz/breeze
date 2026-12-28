package notebook

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/lukemuz/breeze/internal/shelf"
)

func open(t *testing.T, dir string) (*Store, error) {
	t.Helper()
	files, err := shelf.Open(filepath.Join(dir, "files"), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	return Open(dir, files)
}

func titled(t *testing.T, s *Store, title string) Note {
	t.Helper()
	all, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range all {
		if n.Title == title {
			return n
		}
	}
	t.Fatalf("no note %q in %+v", title, all)
	return Note{}
}

// People may do anything to their files in other apps.
func TestFilesAreTheUsers(t *testing.T) {
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	save := func(n Note) Note {
		t.Helper()
		n, err := s.Save(n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	at := func(parts ...string) string { return filepath.Join(append([]string{dir, "files"}, parts...)...) }
	move := func(from, to string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(to), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	plan := save(Note{Metadata: Metadata{Title: "Plan", Project: "Trip", Access: "always"}, Body: "Lisbon"})
	twin := save(Note{Metadata: Metadata{Title: "Plan", Project: "Trip"}, Body: "Porto"})
	if raw, err := os.ReadFile(at("Trip", "Plan.md")); err != nil || string(raw) != "Lisbon" {
		t.Fatalf("not a plain file: %q %v", raw, err)
	}
	if twin.File != "Plan 2.md" {
		t.Fatal(twin.File)
	}
	// A new title and folder in Breeze rename and move the file.
	twin.Title, twin.Project = "Porto: plan?", "Later"
	if twin = save(twin); twin.File != "Porto- plan-.md" {
		t.Fatal(twin.File)
	}
	if _, err := os.Stat(at("Later", "Porto- plan-.md")); err != nil {
		t.Fatal(err)
	}
	// A new name and folder on disk do the same in Breeze.
	move(at("Trip", "Plan.md"), at("Lisbon", "Itinerary.md"))
	got := titled(t, s, "Itinerary")
	if got.ID != plan.ID || got.Project != "Lisbon" || got.Access != "always" || got.Body != "Lisbon" {
		t.Fatalf("lost track of a file: %+v", got)
	}
	// The same goes for a whole folder.
	if _, err := s.EnsureFolder("Later"); err != nil {
		t.Fatal(err)
	}
	move(at("Later"), at("Someday"))
	if got = titled(t, s, "Porto: plan?"); got.ID != twin.ID || got.Project != "Later" || s.Folder("Later") != at("Someday") {
		t.Fatalf("lost track of a folder: %+v", got)
	}
	// A new file is a note that chats can use, and odd ones are left alone.
	for name, text := range map[string]string{"Shopping.md": "- [ ] Milk", "photo.md": "\xff\xfe", ".hidden.md": "x", "other.txt": "x"} {
		if err := os.WriteFile(at("Lisbon", name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got = titled(t, s, "Shopping"); !got.InChat() || got.Project != "Lisbon" || len(got.Tasks) != 1 {
		t.Fatalf("%+v", got)
	}
	if all, _ := s.List(); len(all) != 3 {
		t.Fatalf("%+v", all)
	}
	// A deleted file is gone, and back with everything Breeze knew about it.
	move(at("Lisbon", "Itinerary.md"), at("..", "away.md"))
	if _, err := s.Get(plan.ID); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
	move(at("..", "away.md"), at("Back.md"))
	if s, err = open(t, dir); err != nil {
		t.Fatal(err)
	}
	if got = titled(t, s, "Back"); got.ID != plan.ID || got.Access != "always" || got.Project != "" {
		t.Fatalf("%+v", got)
	}
}

// Moving and editing a private note at once must not show it to a chat.
func TestPrivateNoteStaysPrivate(t *testing.T) {
	dir := t.TempDir()
	s, _ := open(t, dir)
	if _, err := s.Save(Note{Metadata: Metadata{Title: "Diary", Access: "private"}, Body: "secret"}); err != nil {
		t.Fatal(err)
	}
	files := filepath.Join(dir, "files")
	if err := os.Remove(filepath.Join(files, "Diary.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "Journal.md"), []byte("secret, and more"), 0600); err != nil {
		t.Fatal(err)
	}
	if n := titled(t, s, "Journal"); n.InChat() {
		t.Fatalf("%+v", n)
	}
}

// Earlier versions kept notes in Breeze's private storage.
func TestOldNotesBecomeFiles(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "notebook")
	put := func(name string, m Metadata, body string) string {
		t.Helper()
		raw, err := whole(Note{Metadata: m, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(old, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return shelf.Sum(raw)
	}
	about := put("about-me-1.md", Metadata{Title: "About me", Access: "always"}, "Likes trains\n")
	trip := put("folder-trip-ab/plan-2.md", Metadata{Title: "Plan", Project: "Trip", Access: "private", Archived: true}, "")
	for range 2 {
		s, err := open(t, dir)
		if err != nil {
			t.Fatal(err)
		}
		// The same revision keeps Undo working in older chats.
		a, _ := s.Get("about-me-1")
		p, _ := s.Get("plan-2")
		if a.Revision != about || a.Body != "Likes trains\n" || a.Access != "always" || p.Revision != trip || !p.Archived || p.Project != "Trip" {
			t.Fatalf("%+v %+v", a, p)
		}
		if all, _ := s.List(); len(all) != 2 {
			t.Fatalf("%+v", all)
		}
		// As if it had stopped before it was done.
		if err := os.Remove(filepath.Join(dir, "notes.json")); err != nil {
			t.Fatal(err)
		}
	}
	if raw, err := os.ReadFile(filepath.Join(old, "about-me-1.md")); err != nil || shelf.Sum(raw) != about {
		t.Fatal("touched the original", err)
	}
}

func TestMarkdownRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	body := "# Tuesday\r\n- [ ] Call Mira @2028-02-29\r\n~~~md\n- [ ] ignore me\n~~~\n  * [X] Read @2027-02-29\n"
	n, err := s.Save(Note{Metadata: Metadata{Title: "Daily / 笔记", Project: "Home"}, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if n.Access != "private" || len(n.Tasks) != 2 || n.Tasks[0] != (Task{Line: 1, Text: "Call Mira", Due: "2028-02-29"}) || n.Tasks[1].Due != "" || !n.Tasks[1].Done {
		t.Fatalf("note %+v", n)
	}
	path := filepath.Join(dir, "files", "Home", "Daily - 笔记.md")
	b, err := os.ReadFile(path)
	if err != nil || string(b) != body {
		t.Fatalf("not portable %q %v", b, err)
	}
	if _, err = s.Toggle(n.ID, n.Revision, 3, true); err == nil {
		t.Fatal("modified example")
	}
	changed, err := s.Toggle(n.ID, n.Revision, 1, true)
	if err != nil || changed.Body != strings.Replace(body, "[ ]", "[x]", 1) {
		t.Fatalf("toggle %+v %v", changed, err)
	}
	if _, err = s.Save(n); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale save %v", err)
	}
	reopened, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	versions, err := reopened.History(n.ID)
	if err != nil || len(versions) != 1 {
		t.Fatalf("versions %v %v", versions, err)
	}
	old, err := reopened.Version(n.ID, versions[0])
	if err != nil || old.Body != body || old.Metadata != n.Metadata {
		t.Fatalf("old note %+v %v", old, err)
	}
	if _, err = s.Version(n.ID, "../"+versions[0]); !errors.Is(err, ErrMissing) {
		t.Fatal("accepted invalid version")
	}
	if err = os.WriteFile(path, []byte("plain Markdown"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Toggle(n.ID, changed.Revision, 1, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("overwrote external edit %v", err)
	}
	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].Body != "plain Markdown" || list[0].Access != "private" {
		t.Fatalf("external edit %+v %v", list, err)
	}
	if _, err = s.Get("../../settings"); !errors.Is(err, ErrMissing) {
		t.Fatal("accepted traversal")
	}
	if err = os.Symlink(path, filepath.Join(dir, "files", "link.md")); err == nil {
		if list, err = s.List(); err != nil || len(list) != 1 {
			t.Fatal("followed link")
		}
	}
}

func TestOnlyOneRevisionWins(t *testing.T) {
	s, _ := open(t, t.TempDir())
	n, err := s.Save(Note{Metadata: Metadata{Title: "Project"}, Body: "- [ ] one\n- [ ] two\n"})
	if err != nil {
		t.Fatal(err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := s.Toggle(n.ID, n.Revision, i%2, true); err == nil {
				wins.Add(1)
			} else if !errors.Is(err, ErrConflict) {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("accepted %d writers", wins.Load())
	}
}

func TestNotesAlreadyThereAreNotCopiedAgain(t *testing.T) {
	root := t.TempDir()
	for range 2 {
		data := t.TempDir()
		old := filepath.Join(data, "notebook")
		if err := os.MkdirAll(old, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"plan-0123456789abcdef", "plan-fedcba9876543210"} {
			text := "---\nbreeze: {\"version\":1,\"title\":\"Plan\",\"access\":\"private\"}\n---\nSame text\n"
			if err := os.WriteFile(filepath.Join(old, id+".md"), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		files, err := shelf.Open(root, data, nil)
		if err != nil {
			t.Fatal(err)
		}
		s, err := Open(data, files)
		if err != nil {
			t.Fatal(err)
		}
		notes, err := s.List()
		if err != nil || len(notes) != 2 || notes[0].File == notes[1].File || notes[0].Access != "private" {
			t.Fatal(notes, err)
		}
	}
	if names, _ := filepath.Glob(filepath.Join(root, "*")); len(names) != 2 {
		t.Fatal(names)
	}
}
