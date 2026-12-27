package artifacts

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lukemuz/breeze/internal/shelf"
)

func open(t *testing.T, dir string) (*Store, error) {
	t.Helper()
	files, err := shelf.Open(filepath.Join(dir, "files"), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	return Open(dir, files, func(chat string) string { return map[string]string{"c1": "Trips"}[chat] })
}

// Pages are the user's files, with their data next to them.
func TestPagesAreOrdinaryFiles(t *testing.T) {
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	at := func(parts ...string) string { return filepath.Join(append([]string{dir, "files"}, parts...)...) }
	check := func(slug, title, folder, html, data string) {
		t.Helper()
		got, err := s.Get(slug)
		raw, dataErr := s.GetData(slug)
		if err != nil || dataErr != nil || got.Title != title || got.Folder != folder || got.HTML != html || string(raw) != data {
			t.Fatal(got, string(raw), err, dataErr)
		}
	}
	made, err := s.Put(Meta{Title: "Money", Chat: "c2"}, "one")
	if err != nil || s.PutData("money", []byte(`{"n":1}`)) != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"Money.html": "one", "Money.json": `{"n":1}`} {
		if raw, err := os.ReadFile(at(name)); err != nil || string(raw) != want {
			t.Fatal(name, string(raw), err)
		}
	}
	// It goes along with its chat, and follows a new title.
	if err := s.FileChat("c2", "Home"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(Meta{Slug: "money", Title: "Budget"}, "two"); err != nil {
		t.Fatal(err)
	}
	check("money", "Budget", "Home", "two", `{"n":1}`)
	if made.File != "Money.html" || isFile(at("Money.html")) || !isFile(at("Home", "Budget.html")) || !isFile(at("Home", "Budget.json")) {
		t.Fatal("left files behind")
	}
	// The user moves it, and drops in a page of their own.
	if err := os.Rename(at("Home", "Budget.html"), at("Spending.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at("Home", "Map.html"), []byte("map"), 0o600); err != nil {
		t.Fatal(err)
	}
	check("money", "Spending", "", "two", `{"n":1}`)
	if list, _ := s.List(); len(list) != 4 {
		t.Fatal(list)
	}
	check("map", "Map", "Home", "map", "{}")
	if ids := versionIDs(t, s, "money"); len(ids) != 2 {
		t.Fatal(ids)
	}
	// Undoing a new title renames the file back.
	id, err := s.Checkpoint("money")
	if err == nil {
		_, err = s.Put(Meta{Slug: "money", Title: "Wealth"}, "three")
	}
	revision, _ := s.Revision("money", "html")
	if err != nil || s.Revert("money", "html", id, revision) != nil || !isFile(at("Spending.html")) || isFile(at("Wealth.html")) {
		t.Fatal(err)
	}
	check("money", "Spending", "", "two", `{"n":1}`)
	if err := s.Delete("money"); err != nil || isFile(at("Spending.html")) || isFile(at("Spending.json")) {
		t.Fatal("left a deleted page", err)
	}
	if err := s.PutData("money", []byte("{}")); err == nil {
		t.Fatal("saved data for no page")
	}
}

// Earlier versions kept pages in Breeze's private storage.
func TestOldPagesBecomeFiles(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		".seeded": "x", "trip.html": "page", "trip.data.json": `{"a":1}`, "trip.html.previous": "before",
		"trip.meta.json": `{"slug":"trip","title":"Trip: 2027","pinned":true,"chat":"c1"}`, "bare.html": "bare",
	} {
		if err := os.WriteFile(filepath.Join(old, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		s, err := open(t, dir)
		if err != nil {
			t.Fatal(err)
		}
		list, _ := s.List()
		trip, err := s.Get("trip")
		data, _ := s.GetData("trip")
		if err != nil || len(list) != 2 || !trip.Pinned || trip.Folder != "Trips" || trip.File != "Trip- 2027.html" || trip.HTML != "page" || string(data) != `{"a":1}` {
			t.Fatal(list, trip, string(data), err)
		}
		if ids := versionIDs(t, s, "trip"); len(ids) != 2 {
			t.Fatal(ids)
		}
	}
	if raw, err := os.ReadFile(filepath.Join(old, "trip.html")); err != nil || string(raw) != "page" {
		t.Fatal("touched the original", err)
	}
	// A deleted page does not come back from there.
	s, _ := open(t, dir)
	if err := s.Delete("trip"); err != nil {
		t.Fatal(err)
	}
	if s, _ = open(t, dir); s != nil {
		if list, _ := s.List(); len(list) != 1 {
			t.Fatal(list)
		}
	}
}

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

func TestPagesAlreadyThereAreNotCopiedAgain(t *testing.T) {
	root := t.TempDir()
	legacy := map[string]string{
		".seeded": "x", "trip.html": "page", "trip.data.json": `{"a":1}`, "trip.meta.json": `{"slug":"trip","title":"Trip"}`,
		"twin.html": "page", "twin.meta.json": `{"slug":"twin","title":"Trip"}`,
	}
	var s *Store
	for range 2 {
		data := t.TempDir()
		if err := os.MkdirAll(filepath.Join(data, "artifacts"), 0o700); err != nil {
			t.Fatal(err)
		}
		for name, text := range legacy {
			if err := os.WriteFile(filepath.Join(data, "artifacts", name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		files, err := shelf.Open(root, data, nil)
		if err != nil {
			t.Fatal(err)
		}
		if s, err = Open(data, files, nil); err != nil {
			t.Fatal(err)
		}
		if err := s.PutData("trip", []byte(`{"a":2}`)); err != nil {
			t.Fatal(err)
		}
	}
	names, _ := filepath.Glob(filepath.Join(root, "*"))
	list, _ := s.List()
	data, _ := s.GetData("trip")
	if len(names) != 3 || len(list) != 2 || list[0].File == list[1].File || string(data) != `{"a":2}` {
		t.Fatal(names, list, string(data))
	}
}

func TestEveryVersionIsAFile(t *testing.T) {
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	files, saved := filepath.Join(dir, "files"), filepath.Join(dir, "artifacts")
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
	if err := os.WriteFile(filepath.Join(files, "Trip.html"), []byte("mine"), 0o600); err != nil {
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
		raw, err := os.ReadFile(filepath.Join(saved, "versions", "trip", fmt.Sprintf("%04d.html", id)))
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
	s, err := open(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(Meta{Slug: "trip"}, "new"); err != nil {
		t.Fatal(err)
	}
	// As an earlier release left it.
	if err := os.RemoveAll(s.versionDir("trip")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "trip.html.previous"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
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
	s, err := open(t, t.TempDir())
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
	s, err := open(t, t.TempDir())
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
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	fresh, _ := s.Get("focus-board")
	if strings.Contains(fresh.HTML, "linked goals") || strings.Contains(fresh.HTML, "IS_WEEK") {
		t.Fatal("starter is out of date")
	}
	path := filepath.Join(dir, "files", "Project progress.html")
	stale := "an old starter"
	oldStarters[fmt.Sprintf("%x", sha256.Sum256([]byte(stale)))] = true
	for text, want := range map[string]string{stale: fresh.HTML, stale + " I changed": stale + " I changed"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if s, err = open(t, dir); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Get("focus-board"); got.HTML != want {
			t.Fatalf("%q became %q", text, got.HTML[:40])
		}
	}
}
