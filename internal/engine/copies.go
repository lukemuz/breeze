package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/chats"
)

// A task can work in a copy of the project, so that several can change it at
// once. The copy is a Git worktree that starts from the files as they are,
// committed or not. The user looks at the result and brings it into the
// project, or throws it away.

var errNoCopy = errors.New("this chat has no separate copy")

func (e *Engine) copyDir(chat string) string { return filepath.Join(e.DataDir, "copies", chat) }

func (e *Engine) copied(ctx context.Context, session string) (chats.Chat, error) {
	c, err := e.chat(ctx, session)
	if err == nil && (c.Task == nil || c.Task.Copy == "") {
		err = errNoCopy
	}
	return c, err
}

func (e *Engine) makeCopy(ctx context.Context, chat, folder string) error {
	root, err := e.FolderPath(folder, true)
	if err != nil {
		return err
	}
	if !ownsGit(root) {
		return errors.New("a separate copy needs a Git repository. Start the task without one")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	scratch, err := os.MkdirTemp("", "breeze-git-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	e.gitMu.Lock()
	defer e.gitMu.Unlock()
	base, err := snapshot(ctx, root, filepath.Join(scratch, "index"))
	if err != nil {
		return err
	}
	dir := e.copyDir(chat)
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	if _, err := git(ctx, root, nil, "", "-c", "core.hooksPath="+os.DevNull, "worktree", "add", "-q", "--detach", dir, base); err != nil {
		return err
	}
	copyPackages(ctx, root, dir)
	return e.changeChat(ctx, chat, func(c *chats.Chat) error {
		c.Task.Copy = base
		return nil
	})
}

// copyPackages brings installed packages along where the disk can share them,
// because tests need them and Git does not track them.
func copyPackages(ctx context.Context, root, dir string) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	list, err := git(ctx, root, nil, "", "ls-files", "-o", "-i", "--exclude-standard", "--directory", "-z")
	if err != nil {
		return
	}
	for _, name := range zeroSplit(list) {
		name = strings.TrimSuffix(name, "/")
		if base := filepath.Base(name); base != "node_modules" && base != "vendor" {
			continue
		}
		to := filepath.Join(dir, name)
		if exec.CommandContext(ctx, "cp", "-a", "--reflink=always", filepath.Join(root, name), to).Run() != nil {
			_ = os.RemoveAll(to)
		}
	}
}

func (e *Engine) removeCopy(ctx context.Context, c chats.Chat) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	dir := e.copyDir(c.ID)
	root, err := e.FolderPath(c.Folder, true)
	if err == nil {
		_, err = git(ctx, root, nil, "", "worktree", "remove", "--force", dir)
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		if root != "" {
			_, _ = git(ctx, root, nil, "", "worktree", "prune")
		}
	}
}

// EndCopy settles a task's separate copy. "bring" merges its changes into the
// project's files without committing them. If both sides changed the same
// lines, nothing happens and the files are returned. "combine" then puts the
// project's changes into the copy and asks the chat to sort them out.
// "discard" throws the copy away.
func (e *Engine) EndCopy(ctx context.Context, session, action string) (conflicts []string, err error) {
	c, err := e.copied(ctx, session)
	if err != nil {
		return nil, err
	}
	if e.SessionBusy(c.ID) {
		return nil, ErrBusy
	}
	e.gitMu.Lock()
	defer e.gitMu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	ended := chats.CopyDiscarded
	if action != "discard" {
		ended = chats.CopyBrought
		root, err := e.FolderPath(c.Folder, true)
		if err != nil {
			return nil, err
		}
		if conflicts, err = e.mergeCopy(ctx, c, root, action == "combine"); err != nil || len(conflicts) > 0 {
			return conflicts, err
		}
	}
	if err := e.changeChat(ctx, c.ID, func(c *chats.Chat) error {
		c.Task.Copy, c.Task.Ended = "", ended
		return nil
	}); err != nil {
		return nil, err
	}
	e.removeCopy(ctx, c)
	e.Changed()
	return nil, nil
}

func (e *Engine) mergeCopy(ctx context.Context, c chats.Chat, root string, combine bool) ([]string, error) {
	scratch, err := os.MkdirTemp("", "breeze-git-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	dir := e.copyDir(c.ID)
	ourIndex, theirIndex := filepath.Join(scratch, "ours"), filepath.Join(scratch, "theirs")
	ours, err := snapshot(ctx, root, ourIndex)
	if err != nil {
		return nil, err
	}
	theirs, err := snapshot(ctx, dir, theirIndex)
	if err != nil {
		return nil, err
	}
	out, err := git(ctx, root, nil, "", "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", "--merge-base="+c.Task.Copy, ours, theirs)
	var problem *gitError
	if err != nil && (!errors.As(err, &problem) || problem.exit != 1) {
		return nil, err
	}
	result := zeroSplit(out)
	if len(result) == 0 {
		return nil, errors.New("Git could not combine the changes")
	}
	merged, conflicts := result[0], slices.Compact(result[1:])
	if !combine {
		if len(conflicts) > 0 {
			return conflicts, nil
		}
		// This refuses to touch a file that changed since the snapshot.
		_, err = git(ctx, root, []string{"GIT_INDEX_FILE=" + ourIndex}, "", "read-tree", "-m", "-u", ours, merged)
		return nil, err
	}
	if _, err := git(ctx, dir, []string{"GIT_INDEX_FILE=" + theirIndex}, "", "read-tree", "-m", "-u", theirs, merged); err != nil {
		return nil, err
	}
	// From here on, only the task's own work counts as changed.
	if _, err := git(ctx, dir, nil, "", "reset", "-q", ours); err != nil {
		return nil, err
	}
	if err := e.changeChat(ctx, c.ID, func(c *chats.Chat) error { c.Task.Copy = ours; return nil }); err != nil {
		return nil, err
	}
	text := "The project changed while you worked. Its changes are now in this copy next to yours."
	if len(conflicts) > 0 {
		text += " These files have conflict markers: " + strings.Join(conflicts, ", ") + ". Keep what both sides meant to do, remove every marker, and run the tests."
	}
	return conflicts, e.StartChatRequest(context.Background(), ChatRequest{SessionID: c.ID, Text: text})
}

// copyPrompt tells a model that it works in a copy, or what became of it.
func (e *Engine) copyPrompt(session, place string) string {
	c, err := e.chat(context.Background(), session)
	switch {
	case err != nil || c.Task == nil || place != c.Folder:
		return ""
	case c.Task.Copy != "":
		return "\nYou work in a separate copy of the project, because other work may be changing it at the same time. It started from the project's files, including changes that were not committed. Files that Git ignores may be missing here, such as settings or build output. Do not look for or change the original. Do not commit. The user reviews your changes and brings them into the project.\n"
	case c.Task.Ended == chats.CopyBrought:
		return "\nThis task had a separate copy of the project. The user brought its changes into the project, where you work now.\n"
	case c.Task.Ended == chats.CopyDiscarded:
		return "\nThis task had a separate copy of the project. The user discarded that copy and its changes. You now work in the project itself.\n"
	}
	return ""
}

// copyReport says where a finished task left its changes. A copy without any
// is removed.
func (e *Engine) copyReport(ctx context.Context, session string) string {
	changes, err := e.ProjectChanges(ctx, "", session)
	if err != nil {
		return ""
	}
	if len(changes.Files) == 0 {
		_, _ = e.EndCopy(ctx, session, "discard")
		return ""
	}
	n := len(changes.Files) + changes.More
	if n == 1 {
		return "\n\n1 changed file waits for your review in this task. The project does not have it yet."
	}
	return fmt.Sprintf("\n\n%d changed files wait for your review in this task. The project does not have them yet.", n)
}

// copyChangedCount counts modified and untracked files in a task's copy
// without reading full diffs.
func (e *Engine) copyChangedCount(ctx context.Context, c chats.Chat) int {
	if c.Task == nil || c.Task.Copy == "" {
		return 0
	}
	dir := e.copyDir(c.ID)
	if _, err := os.Stat(dir); err != nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	seen := map[string]bool{}
	if out, err := git(ctx, dir, nil, "", "diff", "--name-only", "--no-renames", "-z", c.Task.Copy); err == nil {
		for _, name := range zeroSplit(out) {
			seen[name] = true
		}
	}
	if out, err := git(ctx, dir, nil, "", "ls-files", "-o", "--exclude-standard", "-z"); err == nil {
		for _, name := range zeroSplit(out) {
			seen[name] = true
		}
	}
	return len(seen)
}

// cleanCopies removes orphaned worktree directories left behind by archived,
// deleted or interrupted tasks and prunes Git's worktree records.
func (e *Engine) cleanCopies(ctx context.Context) {
	copiesDir := filepath.Join(e.DataDir, "copies")
	entries, err := os.ReadDir(copiesDir)
	if err != nil {
		return
	}
	list, err := e.Chats.List(ctx, false)
	if err != nil {
		return
	}
	keep := map[string]bool{}
	for _, c := range list {
		if c.Task != nil && c.Task.Copy != "" {
			keep[c.ID] = true
		}
	}
	removed := false
	for _, entry := range entries {
		if keep[entry.Name()] {
			continue
		}
		if os.RemoveAll(filepath.Join(copiesDir, entry.Name())) == nil {
			removed = true
		}
	}
	if !removed {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	e.gitMu.Lock()
	defer e.gitMu.Unlock()
	for _, f := range e.linkedFolders() {
		if ownsGit(f.root) {
			_, _ = git(ctx, f.root, nil, "", "worktree", "prune")
		}
	}
}
