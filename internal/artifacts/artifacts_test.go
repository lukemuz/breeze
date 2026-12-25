package artifacts

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndependentAppRecovery(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	slug := "focus-board"
	a, err := s.Get(slug)
	if err != nil || !a.Pinned {
		t.Fatal(err)
	}
	edited, err := s.Put(Meta{Slug: slug}, "new")
	if err != nil || !edited.Pinned {
		t.Fatalf("lost pin %v %v", edited, err)
	}
	for _, v := range []string{"1", "2", "2"} {
		if err = s.PutData(slug, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Undo(slug, "html"); err != nil {
		t.Fatal(err)
	}
	restored, _ := s.Get(slug)
	if restored.HTML != a.HTML {
		t.Fatal("wrong HTML")
	}
	if b, _ := s.GetData(slug); string(b) != "2" {
		t.Fatal("HTML changed data")
	}
	if err = s.Undo(slug, "data"); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.GetData(slug); string(b) != "1" {
		t.Fatal("wrong data")
	}
	if err = s.Undo(slug, "html"); err != nil {
		t.Fatal(err)
	}
	if redone, _ := s.Get(slug); redone.HTML != "new" {
		t.Fatal("cannot redo")
	}
	if err = s.Delete(slug); err != nil {
		t.Fatal(err)
	}
	if err = s.Undo(slug, "data"); err == nil {
		t.Fatal("leaked deleted data")
	}
}

func TestStartersAreRenewedUnlessChanged(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	fresh, _ := s.Get("focus-board")
	if strings.Contains(fresh.HTML, "linked goals") || strings.Contains(fresh.HTML, "IS_WEEK") {
		t.Fatal("starter is out of date")
	}
	path := filepath.Join(dir, "artifacts", "focus-board.html")
	stale := "an old starter"
	oldStarters[fmt.Sprintf("%x", sha256.Sum256([]byte(stale)))] = true
	for text, want := range map[string]string{stale: fresh.HTML, stale + " I changed": stale + " I changed"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if s, err = Open(dir); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Get("focus-board"); got.HTML != want {
			t.Fatalf("%q became %q", text, got.HTML[:40])
		}
	}
}
