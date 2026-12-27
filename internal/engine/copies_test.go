package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/shell"
	"github.com/lukemuz/luft"
)

func repo(t *testing.T, e *Engine, files map[string]string) (root, session string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "none"))
	root, session = linkedProject(t, e, files)
	sh(t, root, "git init -q -b main . && git config user.name T && git config user.email t@example.com && git add -A && git commit -qm First")
	return root, session
}

func sh(t *testing.T, dir, line string) string {
	t.Helper()
	cmd := exec.Command("sh", "-c", line)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", line, err, out)
	}
	return strings.TrimSpace(string(out))
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func got(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func names(c ProjectChanges) (out []string) {
	for _, f := range c.Files {
		out = append(out, f.Status+" "+f.Path)
	}
	return out
}

func TestProjectChangesAndCommit(t *testing.T) {
	e := newTestEngine(t)
	root, _ := repo(t, e, map[string]string{"a.txt": "one\ntwo\n", "b.txt": "gone\n", "c.txt": "c\n", ".gitignore": "build\n"})
	see := func() ProjectChanges {
		t.Helper()
		c, err := e.ProjectChanges(t.Context(), "demo", "")
		if err != nil || !c.Git || c.Branch != "main" {
			t.Fatalf("%+v %v", c, err)
		}
		return c
	}
	if c := see(); len(c.Files) != 0 {
		t.Fatalf("%+v", c)
	}
	put(t, filepath.Join(root, "a.txt"), "one\n2\n")
	put(t, filepath.Join(root, "né w.txt"), "new\n")
	put(t, filepath.Join(root, ".env"), "KEY=1\n")
	put(t, filepath.Join(root, "build"), "ignored\n")
	put(t, filepath.Join(root, "c.txt"), "staged\n")
	sh(t, root, "rm b.txt && git add c.txt")
	c := see()
	if !slices.Equal(names(c), []string{"new .env", "changed a.txt", "deleted b.txt", "changed c.txt", "new né w.txt"}) {
		t.Fatalf("%q", names(c))
	}
	if a := c.Files[1]; a.Added != 1 || a.Removed != 1 || !strings.Contains(a.Diff, "-two\n+2") || !c.Files[0].Private || c.Files[4].Diff != "+new\n" {
		t.Fatalf("%+v", c.Files)
	}

	// Only what was chosen is committed. The rest keeps its state.
	if _, err := e.CommitChanges(t.Context(), "demo", " ", []string{"a.txt"}); err == nil {
		t.Fatal("a commit needs a message")
	}
	if _, err := e.CommitChanges(t.Context(), "demo", "x", []string{"nope.txt"}); err == nil {
		t.Fatal("unknown file")
	}
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	put(t, hook, "#!/bin/sh\necho 'tests failed' >&2\nexit 1\n")
	if err := os.Chmod(hook, 0700); err != nil {
		t.Fatal(err)
	}
	before := sh(t, root, "git status --porcelain")
	if _, err := e.CommitChanges(t.Context(), "demo", "Stopped", []string{"né w.txt"}); err == nil || !strings.Contains(err.Error(), "tests failed") {
		t.Fatal(err)
	}
	if now := sh(t, root, "git status --porcelain"); now != before {
		t.Fatalf("a failed commit left something behind:\n%s\n%s", before, now)
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	if id, err := e.CommitChanges(t.Context(), "demo", "Second\n\nWith -- odd text", []string{"a.txt", "b.txt", "né w.txt"}); err != nil || id == "" {
		t.Fatal(id, err)
	}
	if left := names(see()); !slices.Equal(left, []string{"new .env", "changed c.txt"}) {
		t.Fatalf("%q", left)
	}
	if staged := sh(t, root, "git diff --cached --name-only"); staged != "c.txt" {
		t.Fatal(staged)
	}
}

func TestChangesWithoutCommitsOrGit(t *testing.T) {
	e := newTestEngine(t)
	root, _ := linkedProject(t, e, map[string]string{"a.txt": "one\n"})
	if c, err := e.ProjectChanges(t.Context(), "demo", ""); err != nil || c.Git {
		t.Fatalf("%+v %v", c, err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "none"))
	sh(t, root, "git init -q -b main . && git config user.name T && git config user.email t@example.com")
	if c, err := e.ProjectChanges(t.Context(), "demo", ""); err != nil || !slices.Equal(names(c), []string{"new a.txt"}) {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := e.CommitChanges(t.Context(), "demo", "First", []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
}

// taskIn runs a task in its own copy to the end and returns its chat.
func taskIn(t *testing.T, e *Engine, parent, brief string, steps ...luft.ProviderResponse) string {
	t.Helper()
	e.SetCustomProvider(&scriptedProvider{turns: append(steps, say("Finished"))})
	id, err := e.startTask(t.Context(), parent, "demo", brief, brief, e.resolved(e.Settings.Get()), true)
	if err != nil {
		t.Fatal(err)
	}
	e.Wait()
	return id
}

func TestTaskInSeparateCopy(t *testing.T) {
	e := newTestEngine(t)
	root, session := repo(t, e, map[string]string{"a.txt": "one\ntwo\nthree\nfour\nfive\n", "b.txt": "b\n"})
	put(t, filepath.Join(root, "draft.txt"), "not committed\n")
	put(t, filepath.Join(root, "b.txt"), "b, also not committed\n")
	status := sh(t, root, "git status --porcelain")

	// It starts from the files as they are and needs no approval.
	id := taskIn(t, e, session, "Change the end",
		call("read_file", "one", args{"path": "draft.txt"}),
		call(editTool, "two", map[string]any{"path": "a.txt", "edits": []map[string]any{{"before": "five", "after": "5"}}}),
		call(writeTool, "three", args{"path": "new.txt", "content": "hello\n"}),
	)
	if text := got(t, filepath.Join(root, "a.txt")); !strings.HasSuffix(text, "five\n") || sh(t, root, "git status --porcelain") != status {
		t.Fatal("the project changed", text)
	}
	c, err := e.ProjectChanges(t.Context(), "", id)
	if err != nil || !c.Copy || !slices.Equal(names(c), []string{"changed a.txt", "new new.txt"}) {
		t.Fatalf("%+v %v", c, err)
	}
	rows := said(t, e, session)
	if last := rows[len(rows)-1]; !strings.Contains(last, "2 changed files wait for your review") {
		t.Fatal(last)
	}
	if prompt := e.filesPrompt(id, "demo"); !strings.Contains(prompt, "separate copy") {
		t.Fatal(prompt)
	}

	// Changes elsewhere, and elsewhere in the same file, come together.
	put(t, filepath.Join(root, "a.txt"), "1\ntwo\nthree\nfour\nfive\n")
	head := sh(t, root, "git rev-parse HEAD")
	if conflicts, err := e.EndCopy(t.Context(), id, "bring"); err != nil || len(conflicts) > 0 {
		t.Fatal(conflicts, err)
	}
	if text := got(t, filepath.Join(root, "a.txt")); text != "1\ntwo\nthree\nfour\n5\n" || got(t, filepath.Join(root, "new.txt")) != "hello\n" || got(t, filepath.Join(root, "b.txt")) != "b, also not committed\n" {
		t.Fatal(text)
	}
	if sh(t, root, "git rev-parse HEAD") != head || sh(t, root, "git diff --cached --name-only") != "" {
		t.Fatal("bringing changes in must not commit or stage them")
	}
	if _, err := os.Stat(e.copyDir(id)); err == nil || strings.Contains(sh(t, root, "git worktree list"), id) {
		t.Fatal("the copy should be gone")
	}
	if _, err := e.EndCopy(t.Context(), id, "bring"); err == nil {
		t.Fatal("brought in twice")
	}
	// The chat goes on in the project itself, where its changes can be undone.
	if f, err := e.workFolder(id, "demo"); err != nil || f.root != root || f.project != "" {
		t.Fatal(f, err)
	}
	if prompt := e.filesPrompt(id, "demo"); !strings.Contains(prompt, "brought its changes") {
		t.Fatal(prompt)
	}
}

func TestCopyConflicts(t *testing.T) {
	e := newTestEngine(t)
	root, session := repo(t, e, map[string]string{"a.txt": "one\n", "b.txt": "b\n"})
	id := taskIn(t, e, session, "Change it", call(editTool, "one", map[string]any{"path": "a.txt", "edits": []map[string]any{{"before": "one", "after": "task"}}}))
	put(t, filepath.Join(root, "a.txt"), "user\n")
	put(t, filepath.Join(root, "b.txt"), "b2\n")

	// Nothing is touched while both sides changed the same line.
	conflicts, err := e.EndCopy(t.Context(), id, "bring")
	if err != nil || !slices.Equal(conflicts, []string{"a.txt"}) || got(t, filepath.Join(root, "a.txt")) != "user\n" {
		t.Fatal(conflicts, err)
	}
	// The task sorts it out in its copy.
	p := &scriptedProvider{turns: []luft.ProviderResponse{call(writeTool, "two", args{"path": "a.txt", "content": "user and task\n"}), say("Combined")}}
	e.SetCustomProvider(p)
	if _, err := e.EndCopy(t.Context(), id, "combine"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the task", func() bool { return !e.SessionBusy(id) })
	if text := got(t, filepath.Join(e.copyDir(id), "b.txt")); text != "b2\n" {
		t.Fatal("the project's other changes are missing", text)
	}
	if c, err := e.ProjectChanges(t.Context(), "", id); err != nil || !slices.Equal(names(c), []string{"changed a.txt"}) {
		t.Fatalf("%+v %v", c, err)
	}
	if conflicts, err := e.EndCopy(t.Context(), id, "bring"); err != nil || len(conflicts) > 0 || got(t, filepath.Join(root, "a.txt")) != "user and task\n" {
		t.Fatal(conflicts, err)
	}
}

func TestCopyDiscardedOrUnused(t *testing.T) {
	e := newTestEngine(t)
	root, session := repo(t, e, map[string]string{"a.txt": "one\n"})
	id := taskIn(t, e, session, "Change it", call(writeTool, "one", args{"path": "a.txt", "content": "task\n"}))
	if _, err := e.EndCopy(t.Context(), id, "discard"); err != nil || got(t, filepath.Join(root, "a.txt")) != "one\n" {
		t.Fatal(err)
	}
	// A task that changed nothing leaves no copy to review.
	id = taskIn(t, e, session, "Only look", call("read_file", "one", args{"path": "a.txt"}))
	if c, err := e.Chats.Get(t.Context(), id); err != nil || c.Task.Copy != "" || c.Task.Ended != chats.CopyDiscarded {
		t.Fatalf("%+v %v", c.Task, err)
	}
	// Deleting a chat deletes its copy.
	id = taskIn(t, e, session, "Change it", call(writeTool, "one", args{"path": "a.txt", "content": "task\n"}))
	c, err := e.Chats.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteThread(t.Context(), id, c.Head); err != nil {
		t.Fatal(err)
	}
	if left := sh(t, root, "git worktree list | wc -l"); left != "1" {
		t.Fatal(left)
	}
	// Without Git there is nothing to copy from.
	if err := os.RemoveAll(filepath.Join(root, ".git")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.startTask(t.Context(), session, "demo", "x", "x", e.resolved(e.Settings.Get()), true); err == nil || !strings.Contains(err.Error(), "Git repository") {
		t.Fatal(err)
	}
}

func TestCommandsInSeparateCopy(t *testing.T) {
	if !shell.Sandboxed() {
		t.Skip("needs a sandbox")
	}
	e := newTestEngine(t)
	root, session := repo(t, e, map[string]string{"a.txt": "one\n"})
	id := taskIn(t, e, session, "Change it", call(writeTool, "one", args{"path": "a.txt", "content": "task\n"}))
	for _, b := range e.fileBindings(id, "demo") {
		if b.Tool.Name != runTool {
			continue
		}
		// Git works there without asking. The project cannot be seen, and
		// neither it nor its history can be changed.
		out, err := b.Func(t.Context(), []byte(`{"command":"git status --short; git log --oneline | wc -l; touch `+root+`/x `+root+`/.git/x; cat `+root+`/a.txt"}`))
		if err != nil || !strings.HasPrefix(out, " M a.txt\n2\n") || !strings.Contains(out, ".git/x': Read-only") || !strings.Contains(out, "a.txt: No such file") {
			t.Fatal(out, err)
		}
		if _, err := os.Stat(filepath.Join(root, "x")); err == nil {
			t.Fatal("the command reached the project")
		}
		return
	}
	t.Fatal("no command tool")
}
