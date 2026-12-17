package memory

import (
	"strings"
	"testing"
)

func TestMemoryFilesAndPrompt(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Put("../settings", "override"); err == nil {
		t.Fatal("unknown key accepted")
	}
	if _, err = s.Put("loops", "Plan"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AppendLine("loops", "  follow up "); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Put("today", strings.Repeat("x", 3100)+"hidden"); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	prompt := s.PromptContext()
	if !strings.Contains(prompt, "Plan\n- follow up") || strings.Contains(prompt, "hidden") || !strings.Contains(prompt, "truncated") {
		t.Fatal("wrong prompt")
	}
}
