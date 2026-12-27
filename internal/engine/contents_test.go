package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/projects"
)

func TestFoldersShowTheirRealFiles(t *testing.T) {
	e := newTestEngine(t)
	names := func(folder, path string) (out [][]string) {
		t.Helper()
		places, err := e.Contents(folder, path)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range places {
			list := []string{}
			for _, it := range p.Items {
				list = append(list, it.Name)
			}
			slices.Sort(list)
			out = append(out, list)
		}
		return out
	}
	n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Hotels", Project: "Trip", Access: "general"}, Body: "Four so far"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Artifacts.Put(artifacts.Meta{Slug: "budget", Title: "Budget", Folder: "Trip"}, "page"); err != nil {
		t.Fatal(err)
	}
	if err := e.Artifacts.PutData("budget", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.Shelf.Root, "Trip")
	for _, name := range []string{"Map.jpg", ".secret"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := names("Trip", ""); len(got) != 1 || !slices.Equal(got[0], []string{"Budget.html", "Hotels.md", "Map.jpg"}) {
		t.Fatal(got)
	}
	places, _ := e.Contents("Trip", "")
	for _, it := range places[0].Items {
		if it.Name == "Hotels.md" && it.Note != n.ID || it.Name == "Budget.html" && it.Page != "budget" || it.Modified.IsZero() {
			t.Fatal(it)
		}
	}
	// A folder that the user makes in their file manager is a folder here.
	if err := os.Mkdir(filepath.Join(e.Shelf.Root, "Garden"), 0o700); err != nil {
		t.Fatal(err)
	}
	list, err := e.ProjectList()
	if err != nil || !slices.ContainsFunc(list, func(p projects.Project) bool { return p.Name == "Garden" }) {
		t.Fatal(list, err)
	}
	places, err = e.Contents("", "")
	if err != nil || !slices.ContainsFunc(places[0].Items, func(it Item) bool { return it.Dir && it.Folder == "Trip" }) {
		t.Fatal(places, err)
	}

	// A linked folder shows its own files, and what Breeze made for it.
	code := t.TempDir()
	if err := os.MkdirAll(filepath.Join(code, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"main.go", "src/a.go", ".env"} {
		if err := os.WriteFile(filepath.Join(code, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.SaveFolder(projects.Project{Name: "shop", Title: "Shop", Root: code}, true); err != nil {
		t.Fatal(err)
	}
	if got := names("shop", ""); len(got) != 1 || !slices.Equal(got[0], []string{"main.go", "src"}) {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(e.Shelf.Root, "Shop")); err == nil {
		t.Fatal("made an empty folder for a linked one")
	}
	if got := names("shop", "src"); len(got) != 1 || !slices.Equal(got[0], []string{"a.go"}) {
		t.Fatal(got)
	}
	if _, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Plan", Project: "shop"}, Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if got := names("shop", ""); len(got) != 2 || !slices.Equal(got[1], []string{"Plan.md"}) {
		t.Fatal(got)
	}
	for _, path := range []string{"..", "../x", ".env", "/etc", "main.go"} {
		if _, err := e.Contents("shop", path); err == nil {
			t.Fatal("listed", path)
		}
	}
	if _, err := e.Contents("nowhere", ""); err == nil {
		t.Fatal("listed no folder")
	}
	// Private notes are there, so no command may run in or above it.
	for _, dir := range []string{e.Shelf.Root, dir} {
		if e.CanLink(dir) {
			t.Fatal("linked", dir)
		}
	}
}

func TestShowOnlyWhatTheChatMayUse(t *testing.T) {
	e := newTestEngine(t)
	for _, name := range []string{"Trip", "Home"} {
		if _, err := e.SaveFolder(projects.Project{Name: name, Title: name}, true); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Artifacts.Put(artifacts.Meta{Slug: artifacts.SanitizeSlug(name), Title: name, Folder: name}, "x"); err != nil {
			t.Fatal(err)
		}
	}
	private, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Diary", Project: "Trip"}, Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.CreateInFolder(t.Context(), "Trip", "")
	if err != nil {
		t.Fatal(err)
	}
	events, stop := e.Subscribe()
	defer stop()
	run := func(tool string, in any) error {
		raw, _ := json.Marshal(in)
		for _, b := range e.screenBindings(c.ID) {
			if b.Tool.Name == tool {
				_, err := b.Func(t.Context(), raw)
				return err
			}
		}
		t.Fatal("no tool", tool)
		return nil
	}
	for in, ok := range map[[2]string]bool{
		{"artifact", "trip"}: true, {"artifact", "home"}: false, {"artifact", "gone"}: false,
		{"folder", "Trip"}: true, {"folder", "Home"}: false, {"note", private.ID}: false, {"chat", "x"}: false,
	} {
		if err := run(showTool, map[string]string{"kind": in[0], "id": in[1]}); (err == nil) != ok {
			t.Error(in, err)
		}
	}
	shown := 0
	for len(events) > 0 {
		if ev := <-events; ev.Type == "show" && ev.SessionID == c.ID {
			shown++
		}
	}
	if shown != 2 {
		t.Fatal("shown", shown)
	}
	if err := run("artifact_pin", map[string]any{"slug": "home", "pinned": true}); err == nil {
		t.Fatal("pinned a page of another folder")
	}
	if err := run("artifact_pin", map[string]any{"slug": "trip", "pinned": true}); err != nil {
		t.Fatal(err)
	}
	if a, _ := e.Artifacts.Get("trip"); !a.Pinned {
		t.Fatal("not pinned")
	}

	// Showing a file in a linked folder respects chat scope and hidden/private files.
	code := t.TempDir()
	for name, body := range map[string]string{"main.go": "package main\n", ".env": "SECRET=1\n"} {
		if err := os.WriteFile(filepath.Join(code, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.SaveFolder(projects.Project{Name: "Code", Title: "Code", Root: code}, true); err != nil {
		t.Fatal(err)
	}
	// Trip-scoped chat cannot show files from Code.
	if err := run(showTool, map[string]string{"kind": "file", "id": "main.go", "folder": "Code"}); err == nil {
		t.Fatal("scoped chat showed file from another folder")
	}
	// General chat can show visible files from Code, but not private files or directories.
	runMain := func(in any) error {
		raw, _ := json.Marshal(in)
		for _, b := range e.screenBindings(MainSession) {
			if b.Tool.Name == showTool {
				_, err := b.Func(t.Context(), raw)
				return err
			}
		}
		t.Fatal("no show tool")
		return nil
	}
	if err := runMain(map[string]string{"kind": "file", "id": ".env", "folder": "Code"}); err == nil {
		t.Fatal("showed private .env")
	}
	if err := runMain(map[string]string{"kind": "file", "id": "", "folder": "Code"}); err == nil {
		t.Fatal("showed directory as file")
	}
	if err := runMain(map[string]string{"kind": "file", "id": "main.go", "folder": "Code"}); err != nil {
		t.Fatal("general chat failed to show linked file:", err)
	}
}
