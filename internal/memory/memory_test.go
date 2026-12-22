package memory

import (
	"strings"
	"testing"
)

func TestProfileAndPrompt(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../settings", "loops", "today"} {
		if _, err = s.Put(bad, "override"); err == nil {
			t.Fatalf("unknown key %q accepted", bad)
		}
	}
	if _, err = s.Put("profile", "Prefers direct trains"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AppendLine("profile", "  keep updates short "); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	prompt := s.PromptContext()
	if !strings.Contains(prompt, "Prefers direct trains\n- keep updates short") {
		t.Fatalf("wrong prompt: %q", prompt)
	}
	if _, err = s.Put("profile", strings.Repeat("x", 3100)+"hidden"); err != nil {
		t.Fatal(err)
	}
	truncated := s.PromptContext()
	if strings.Contains(truncated, "hidden") || !strings.Contains(truncated, "truncated") {
		t.Fatalf("profile not truncated: %q", truncated)
	}
}
