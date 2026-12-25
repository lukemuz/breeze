package memory

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNoteStorage(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if s.PromptContext() != "" {
		t.Fatal("a new note should be empty")
	}
	for _, bad := range []string{"../settings", "loops", "today"} {
		if _, err := s.Put(bad, "override", ""); err == nil {
			t.Fatalf("unknown key %q accepted", bad)
		}
	}
	d, err := s.Put("profile", "Prefers direct trains", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Remember("  keep updates short ", ""); err != nil {
		t.Fatal(err)
	}
	// An edit that started before the automatic one must not erase it.
	if _, err = s.Put("profile", "stale", d.Revision); !errors.Is(err, ErrConflict) {
		t.Fatal("lost update", err)
	}
	if _, err = s.Put("profile", strings.Repeat("x", maxNote+1), ""); err == nil {
		t.Fatal("oversized note accepted")
	}
	if got := open(t, dir).PromptContext(); got != "Prefers direct trains\n- keep updates short" {
		t.Fatalf("wrong prompt: %q", got)
	}
}

func TestOldPlaceholderIsRemovedOnlyWhenUntouched(t *testing.T) {
	for body, want := range map[string]string{oldPlaceholder: "", oldPlaceholder + "- Likes tea\n": strings.TrimSpace(oldPlaceholder + "- Likes tea")} {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "memory"), 0o700)
		if err := os.WriteFile(filepath.Join(dir, "memory", "profile.md"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := open(t, dir).PromptContext(); got != want {
			t.Fatalf("got %q", got)
		}
	}
}

func TestRememberAndUndo(t *testing.T) {
	s := open(t, t.TempDir())
	note := func(want string) {
		t.Helper()
		if d, _ := s.Get("profile"); d.Content != want {
			t.Fatalf("got %q, want %q", d.Content, want)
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
	if _, err := s.Put("profile", "# Home\n- Lives in Ohio\n\nFree text stays.\n", ""); err != nil {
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
