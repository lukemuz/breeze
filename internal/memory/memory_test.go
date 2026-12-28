package memory

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/shelf"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	files, err := shelf.Open(filepath.Join(dir, "files"), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	book, err := notebook.Open(dir, files)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, book)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func body(t *testing.T, s *Store) string {
	t.Helper()
	n, err := s.note()
	if err != nil {
		t.Fatal(err)
	}
	return n.Body
}

func TestAboutMeIsANote(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if s.ID() != "" {
		t.Fatal("made an empty note")
	}
	if _, err := s.Remember("  keep updates short ", ""); err != nil {
		t.Fatal(err)
	}
	n, err := s.book.Get(s.ID())
	if err != nil || n.Title != "About me" || n.Access != "always" || n.Project != "" || n.Body != "- keep updates short\n" {
		t.Fatalf("%+v %v", n, err)
	}
	// It stays the same note when the user renames and edits it.
	n.Title, n.Body = "Me", "Prefers direct trains\n"+n.Body
	if n, err = s.book.Save(n); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	if _, err := s.Remember("Likes tea", ""); err != nil || s.ID() != n.ID || body(t, s) != "Prefers direct trains\n- keep updates short\n- Likes tea\n" {
		t.Fatal(body(t, s), err)
	}
	n, _ = s.book.Get(n.ID)
	n.Body = strings.Repeat("x", maxNote)
	if _, err := s.book.Save(n); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember("One more", ""); err == nil {
		t.Fatal("grew without limit")
	}
}

func TestOldMemoryMovesIntoTheNote(t *testing.T) {
	for old, want := range map[string]string{"": "", oldPlaceholder: "", oldPlaceholder + "- Likes tea\n": oldPlaceholder + "- Likes tea\n", "- Likes tea\n": "- Likes tea\n"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "memory", "profile.md")
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			s := open(t, dir)
			if got := body(t, s); got != want || (s.ID() == "") != (want == "") {
				t.Fatalf("got %q", got)
			}
		}
		if kept, err := os.ReadFile(path + ".imported"); err != nil || string(kept) != old {
			t.Fatal("lost the original", err)
		}
	}
}

func TestRememberAndUndo(t *testing.T) {
	s := open(t, t.TempDir())
	note := func(want string) {
		t.Helper()
		if got := body(t, s); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	must := func(text, replaces string) Change {
		t.Helper()
		c, err := s.Remember(text, replaces)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if err := s.save(notebook.Note{Metadata: notebook.Metadata{Title: title, Access: "always"}, Body: "# Home\n- Lives in Ohio\n\nFree text stays.\n"}); err != nil {
		t.Fatal(err)
	}
	moved := must("Lives in Colorado", "- lives in  Ohio")
	note("# Home\n- Lives in Colorado\n\nFree text stays.\n")
	if c := must("lives in colorado", ""); c.ID != "" || !s.Known("LIVES in Colorado") {
		t.Fatal("duplicate recorded")
	}
	tea := must("- Likes tea", "")
	note("# Home\n- Lives in Colorado\n\nFree text stays.\n- Likes tea\n")
	gone := must("", "Likes tea")
	if gone.Removed != "Likes tea" || s.Known("Likes tea") {
		t.Fatal("not forgotten")
	}
	for _, bad := range [][2]string{{"", ""}, {"two\nlines", ""}, {strings.Repeat("x", 301), ""}, {"New", "not there"}} {
		if _, err := s.Remember(bad[0], bad[1]); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := s.Undo(tea.ID); !errors.Is(err, ErrUndo) {
		t.Fatal("undid an entry that is gone", err)
	}
	for _, c := range []Change{gone, moved} {
		if err := s.Undo(c.ID); err != nil {
			t.Fatal(err)
		}
	}
	note("# Home\n- Lives in Ohio\n\nFree text stays.\n- Likes tea\n")
	if err := s.Undo(moved.ID); err == nil {
		t.Fatal("undid twice")
	}
	list, err := s.Changes()
	if err != nil || len(list) != 3 || list[0].ID != gone.ID || !list[0].Undone || list[1].Undone {
		t.Fatalf("changes %+v %v", list, err)
	}
}
