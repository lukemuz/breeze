package inbox

import "testing"

func TestDismissPersists(t *testing.T) {
	dir := t.TempDir()
	changed := 0
	s, err := Open(dir, func() { changed++ })
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Add(Item{Title: "first"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Add(Item{GoalID: "goal", Title: "second"}); err != nil {
		t.Fatal(err)
	}
	if err = s.Dismiss("unknown"); err == nil {
		t.Fatal("unknown id")
	}
	if err = s.Dismiss(first.ID); err != nil || changed != 3 {
		t.Fatal(err, changed)
	}
	s, err = Open(dir, nil)
	if err != nil || len(s.Active()) != 1 || s.Active()[0].GoalID != "goal" {
		t.Fatal("dismissal lost", err)
	}
	s.DismissGoal("goal")
	if len(s.Active()) != 0 {
		t.Fatal("left deleted goal visible")
	}
}
