package notebook

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestMarkdownRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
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
	path := filepath.Join(s.Folder("Home"), n.ID+".md")
	b, err := os.ReadFile(path)
	if err != nil || !strings.HasSuffix(string(b), body) {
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
	reopened, err := Open(dir)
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
	if err = os.Symlink(path, filepath.Join(dir, "notebook", "link.md")); err == nil {
		if _, err = s.Get("link"); err == nil {
			t.Fatal("followed link")
		}
	}
}

func TestOnlyOneRevisionWins(t *testing.T) {
	s, _ := Open(t.TempDir())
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
