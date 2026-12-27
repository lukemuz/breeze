package projects

import (
	"errors"
	"testing"
)

func TestProjectsFollowTheirFolder(t *testing.T) {
	s := Open(t.TempDir())
	root := t.TempDir()
	p, err := s.Save(Project{Name: "code", Title: "code", Root: root, Auto: new(true)})
	if err != nil || p.Auto != nil {
		t.Fatal("saving a folder changed its permission", err)
	}
	child, err := s.WorkIn("code", root, "api")
	if err != nil {
		t.Fatal(err)
	}
	set := func(name string, auto bool) {
		t.Helper()
		if err := s.SetAuto(name, auto); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string, want bool) {
		t.Helper()
		if p, err := s.Get(name); err != nil || want != (p.Auto != nil && *p.Auto) {
			t.Fatal(name, "want", want, p, err)
		}
	}
	set("code", true)
	check(child.Name, true)
	set(child.Name, false)
	set(child.Name, true) // The same as its folder, so it follows that again.
	// A client sends back what it was shown.
	child, _ = s.Get(child.Name)
	child.Title = "API"
	if _, err := s.Save(child); err != nil {
		t.Fatal(err)
	}
	set("code", false)
	check(child.Name, false)
	set(child.Name, true)
	check("code", false)
	check(child.Name, true)

	p, _ = s.Get("code")
	set("code", true)
	p.Root = ""
	if p, err = s.Save(p); err != nil {
		t.Fatal(err)
	}
	check(child.Name, false)
	if s.SetAuto("code", true) == nil {
		t.Fatal("an unlinked folder has nothing to allow")
	}
	p.Root = root
	if _, err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	check("code", false)
}

func TestProjectNamesAndVisibility(t *testing.T) {
	s := Open(t.TempDir())
	if _, err := s.Save(Project{Name: "bad\nkey", Title: "title"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := s.Save(Project{Name: "Move", Title: "Colorado", Color: "Unknown"}); err == nil {
		t.Fatal("accepted an unknown color")
	}
	p := Project{Name: "Move", Title: "Colorado", Color: "Mint"}
	saved, err := s.Save(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Save(p); !errors.Is(err, ErrConflict) {
		t.Fatal("lost update")
	}
	visible, err := s.List([]string{"move", "move", ""}, false)
	if err != nil || len(visible) != 1 || visible[0].Name != "move" || visible[0].ID == saved.ID {
		t.Fatal(visible, err)
	}
	all, err := s.List([]string{"move"}, true)
	if err != nil || len(all) != 2 || all[0].ID != saved.ID || all[0].Title != "Colorado" || all[0].Color != "Mint" {
		t.Fatal(all, err)
	}
}
