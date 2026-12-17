package artifacts

import "testing"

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
