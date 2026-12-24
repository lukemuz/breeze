package artifacts

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func versionIDs(t *testing.T, s *Store, slug string) []int {
	t.Helper()
	list, err := s.Versions(slug)
	if err != nil {
		t.Fatal(err)
	}
	ids := []int{}
	for _, v := range list {
		if v.At == "" {
			t.Fatal("no time")
		}
		ids = append(ids, v.ID)
	}
	return ids
}

func TestEveryVersionIsAFile(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := filepath.Join(dir, "artifacts")
	put := func(html string) {
		t.Helper()
		if _, err := s.Put(Meta{Slug: "trip", Title: "Trip", Description: "Plan", Chat: "c1"}, html); err != nil {
			t.Fatal(err)
		}
	}
	put("one")
	put("two")
	put("two")
	// Someone edits the file directly, then Breeze changes it.
	if err := os.WriteFile(filepath.Join(files, "trip.html"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := versionIDs(t, s, "trip"); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatal(got)
	}
	put("four")
	back, err := s.Restore("trip", 1)
	if err != nil || back.HTML != "one" || back.Title != "Trip" || back.Description != "Plan" || back.Chat != "c1" {
		t.Fatal(back, err)
	}
	for id, want := range []string{1: "one", 2: "two", 3: "mine", 4: "four", 5: "one"} {
		if id == 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(files, "versions", "trip", fmt.Sprintf("%04d.html", id)))
		if html, _ := s.Version("trip", id); err != nil || string(raw) != want || html != want {
			t.Fatal(id, string(raw), html, err)
		}
	}
	if list, _ := s.List(); len(list) != 3 {
		t.Fatal("versions are listed as artifacts")
	}
	for _, slug := range []string{"../trip", "", "nothing"} {
		if _, err := s.Version(slug, 1); err == nil {
			t.Fatal(slug)
		}
		if _, err := s.Restore(slug, 1); err == nil {
			t.Fatal(slug)
		}
		if _, err := s.Versions(slug); err == nil {
			t.Fatal(slug)
		}
	}
	if _, err := s.Restore("trip", 9); err == nil {
		t.Fatal("restored nothing")
	}
	if err := s.Delete("trip"); err != nil {
		t.Fatal(err)
	}
	put("again")
	if got := versionIDs(t, s, "trip"); !slices.Equal(got, []int{1}) {
		t.Fatal("kept deleted versions", got)
	}
}

func TestOldPreviousCopyBecomesAVersion(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"trip.html": "new", "trip.html.previous": "old"} {
		if err := os.WriteFile(filepath.Join(s.dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := versionIDs(t, s, "trip"); !slices.Equal(got, []int{1, 2}) {
		t.Fatal(got)
	}
	if html, _ := s.Version("trip", 1); html != "old" {
		t.Fatal(html)
	}
	if got := versionIDs(t, s, "trip"); len(got) != 2 {
		t.Fatal(got)
	}
}

func TestOldestVersionsMakeRoom(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := range keepVersions + 3 {
		if _, err := s.Put(Meta{Slug: "trip"}, fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	if got := versionIDs(t, s, "trip"); len(got) != keepVersions || got[0] != 4 || got[len(got)-1] != keepVersions+3 {
		t.Fatal(len(got), got[0])
	}
}

func TestDataGoesBackOnItsOwn(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	slug := "focus-board"
	edited, err := s.Put(Meta{Slug: slug}, "new")
	if err != nil || !edited.Pinned {
		t.Fatalf("lost pin %v %v", edited, err)
	}
	for _, v := range []string{"1", "2", "2"} {
		if err = s.PutData(slug, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"1", "2"} {
		if err := s.UndoData(slug); err != nil {
			t.Fatal(err)
		}
		if b, _ := s.GetData(slug); string(b) != want {
			t.Fatal(string(b), want)
		}
	}
	if a, _ := s.Get(slug); a.HTML != "new" {
		t.Fatal("data changed HTML")
	}
	if err = s.Delete(slug); err != nil {
		t.Fatal(err)
	}
	if err = s.UndoData(slug); err == nil {
		t.Fatal("leaked deleted data")
	}
}

func TestEditsAreAllOrNothing(t *testing.T) {
	got, err := Apply("<h1>Trip</h1><p>a</p>", []Edit{{"Trip", "Lisbon"}, {"Lisbon</h1>", "Porto</h1>"}})
	if err != nil || got != "<h1>Porto</h1><p>a</p>" {
		t.Fatal(got, err)
	}
	for _, edits := range [][]Edit{nil, {{"p", "x"}}, {{"", "x"}}, {{"Trip", "x"}, {"gone", "y"}}} {
		if got, err := Apply("<h1>Trip</h1><p>a</p>", edits); err == nil || got != "" {
			t.Fatal(edits, got)
		}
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
