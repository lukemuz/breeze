package projects

import (
	"errors"
	"testing"
)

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
