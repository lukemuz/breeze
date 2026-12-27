package engine

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/shell"
)

var errNotGit = errors.New("this folder is not a Git repository")

// git runs one Git command in dir. It never asks for anything, and takes paths
// literally.
func git(ctx context.Context, dir string, env []string, input string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--literal-pathspecs", "-c", "core.fsmonitor=false", "-c", "core.quotePath=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_") || strings.HasPrefix(kv, "BREEZE_") || strings.HasPrefix(kv, "OPENROUTER_API_KEY=")
	})
	cmd.Env = append(append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C"), env...)
	cmd.Stdin = strings.NewReader(input)
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	shell.Group(cmd)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", errors.New("Git took too long")
		}
		why := strings.TrimSpace(cmp.Or(strings.TrimSpace(problem.String()), out.String()))
		return out.String(), &gitError{why, cmd.ProcessState.ExitCode()}
	}
	return out.String(), nil
}

type gitError struct {
	why  string
	exit int
}

func (e *gitError) Error() string {
	return "Git: " + clip(cmp.Or(strings.TrimPrefix(e.why, "fatal: "), fmt.Sprintf("exit %d", e.exit)), 1200)
}

func gitLine(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := git(ctx, dir, nil, "", args...)
	return strings.TrimSpace(out), err
}

func zeroSplit(out string) []string {
	if out == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
}

// ownsGit reports whether a directory is the top of a repository. Copies need
// that, because Git keeps their history there.
func ownsGit(root string) bool {
	st, err := os.Lstat(filepath.Join(root, ".git"))
	return err == nil && st.IsDir()
}

const (
	// A snapshot reads every new file, so one with a lot of data that Git does
	// not know about is refused.
	maxNewFiles = 5000
	maxNewBytes = 200 << 20
)

// snapshot records a directory as it is now, with files that were not added
// yet, and returns the commit. The real index and branch stay untouched.
// index receives a scratch copy of the index that matches the commit.
func snapshot(ctx context.Context, dir, index string) (string, error) {
	added, err := git(ctx, dir, nil, "", "ls-files", "-o", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}
	names, size := zeroSplit(added), int64(0)
	for _, name := range names {
		if st, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			size += st.Size()
		}
	}
	if len(names) > maxNewFiles || size > maxNewBytes {
		return "", errors.New("this project has too many files that Git does not track. List them in .gitignore first")
	}
	current, err := gitLine(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", err
	}
	// Starting from the real index saves reading files that did not change.
	raw, err := os.ReadFile(current)
	if err == nil {
		err = os.WriteFile(index, raw, 0600)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := git(ctx, dir, env, "", "add", "-A"); err != nil {
		return "", err
	}
	tree, err := git(ctx, dir, env, "", "write-tree")
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", strings.TrimSpace(tree), "-m", "Snapshot by Breeze"}
	if head, err := gitLine(ctx, dir, "rev-parse", "--verify", "-q", "HEAD^{commit}"); err == nil {
		args = append(args, "-p", head)
	}
	commit, err := git(ctx, dir, []string{"GIT_AUTHOR_NAME=Breeze", "GIT_AUTHOR_EMAIL=breeze@localhost", "GIT_COMMITTER_NAME=Breeze", "GIT_COMMITTER_EMAIL=breeze@localhost"}, "", args...)
	return strings.TrimSpace(commit), err
}

// ProjectChanges is everything that differs from the last commit, or from
// what a separate copy started with.
type ProjectChanges struct {
	Git    bool         `json:"git"`
	Branch string       `json:"branch,omitempty"`
	Copy   bool         `json:"copy,omitempty"`
	Files  []FileChange `json:"files"`
	// More counts files left out of a very long list.
	More int `json:"more,omitempty"`
}

type FileChange struct {
	Path    string `json:"path"`
	Status  string `json:"status"` // "changed", "new" or "deleted"
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Diff    string `json:"diff,omitempty"`
	// Private files usually hold credentials, so they start out unselected.
	Private bool `json:"private,omitempty"`
	fresh   bool // Git does not track it yet.
}

const (
	maxShownFiles = 200
	maxShownDiff  = 48 << 10
	maxShownDiffs = 1 << 20
)

func changesIn(ctx context.Context, root, base string) (ProjectChanges, error) {
	out := ProjectChanges{Files: []FileChange{}}
	if inside, err := gitLine(ctx, root, "rev-parse", "--is-inside-work-tree"); err != nil || inside != "true" {
		return out, nil
	}
	out.Git = true
	out.Branch, _ = gitLine(ctx, root, "branch", "--show-current")
	if base == "" {
		var err error
		if base, err = gitLine(ctx, root, "rev-parse", "--verify", "-q", "HEAD^{commit}"); err != nil {
			// Nothing was committed yet, so everything is new.
			if base, err = gitLine(ctx, root, "hash-object", "-t", "tree", "--stdin"); err != nil {
				return out, err
			}
		}
	}
	diff := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--relative"}
	status, err := git(ctx, root, nil, "", append(diff[:len(diff):len(diff)], "--name-status", "-z", base)...)
	if err != nil {
		return out, err
	}
	for f := zeroSplit(status); len(f) > 1; f = f[2:] {
		kind := map[string]string{"A": "new", "D": "deleted"}[f[0]]
		out.Files = append(out.Files, FileChange{Path: f[1], Status: cmp.Or(kind, "changed")})
	}
	counts, err := git(ctx, root, nil, "", append(diff[:len(diff):len(diff)], "--numstat", "-z", base)...)
	if err != nil {
		return out, err
	}
	for i, line := range zeroSplit(counts) {
		if i < len(out.Files) {
			_, _ = fmt.Sscanf(line, "%d\t%d", &out.Files[i].Added, &out.Files[i].Removed)
		}
	}
	untracked, err := git(ctx, root, nil, "", "ls-files", "-o", "--exclude-standard", "-z")
	if err != nil {
		return out, err
	}
	for _, name := range zeroSplit(untracked) {
		if at := slices.IndexFunc(out.Files, func(f FileChange) bool { return f.Path == name }); at >= 0 {
			// Removed from the index but still there.
			out.Files[at].Status, out.Files[at].fresh = "changed", true
			continue
		}
		out.Files = append(out.Files, FileChange{Path: name, Status: "new", fresh: true})
	}
	slices.SortFunc(out.Files, func(a, b FileChange) int { return strings.Compare(a.Path, b.Path) })
	if len(out.Files) > maxShownFiles {
		out.More = len(out.Files) - maxShownFiles
		out.Files = out.Files[:maxShownFiles]
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return out, errRoot
	}
	defer dir.Close()
	total := 0
	for i := range out.Files {
		f := &out.Files[i]
		f.Private = privateFile(f.Path)
		if total > maxShownDiffs {
			f.Diff = "Too much to show here."
			continue
		}
		if f.fresh && f.Status == "new" {
			text, _, _, err := readText(dir, filepath.FromSlash(f.Path))
			if err != nil {
				f.Diff = "Not a text file."
				continue
			}
			f.Added = strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
			f.Diff = addedLines(text)
			if text == "" {
				f.Added, f.Diff = 0, "Empty file."
			}
		} else {
			text, err := git(ctx, root, nil, "", append(diff[:len(diff):len(diff)], base, "--", f.Path)...)
			if err != nil {
				return out, err
			}
			if at := strings.Index(text, "\n@@ "); at >= 0 {
				f.Diff = text[at+1:]
			} else if strings.Contains(text, "\nBinary files ") {
				f.Diff = "Not a text file."
			} else {
				f.Diff = "Only its permissions changed."
			}
		}
		f.Diff = clip(f.Diff, maxShownDiff)
		total += len(f.Diff)
	}
	return out, nil
}

// ProjectChanges lists what changed in a linked folder, or in the separate
// copy a chat works in.
func (e *Engine) ProjectChanges(ctx context.Context, folder, session string) (ProjectChanges, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	root, base := "", ""
	if session != "" {
		c, err := e.copied(ctx, session)
		if err != nil {
			return ProjectChanges{}, err
		}
		root, base = e.copyDir(c.ID), c.Task.Copy
	} else {
		var err error
		if root, err = e.FolderPath(folder, true); err != nil {
			return ProjectChanges{}, err
		}
	}
	out, err := changesIn(ctx, root, base)
	out.Copy = base != ""
	return out, err
}

// CommitChanges commits the chosen files as they are now. What else is staged
// stays staged. The project's hooks run, as in a terminal.
func (e *Engine) CommitChanges(ctx context.Context, folder, message string, paths []string) (string, error) {
	if message = strings.TrimSpace(message); message == "" || len(paths) == 0 {
		return "", errors.New("choose files and write a message")
	}
	root, err := e.FolderPath(folder, true)
	if err != nil {
		return "", err
	}
	e.gitMu.Lock()
	defer e.gitMu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
	defer cancel()
	now, err := changesIn(ctx, root, "")
	if err != nil {
		return "", err
	}
	if !now.Git {
		return "", errNotGit
	}
	var fresh []string
	for _, path := range paths {
		at := slices.IndexFunc(now.Files, func(f FileChange) bool { return f.Path == path })
		if at < 0 {
			return "", fmt.Errorf("%s has no changes any more. Look again before committing", path)
		}
		if now.Files[at].fresh {
			fresh = append(fresh, path)
		}
	}
	if len(fresh) > 0 {
		if _, err := git(ctx, root, nil, "", append([]string{"add", "-N", "--"}, fresh...)...); err != nil {
			return "", err
		}
	}
	if _, err := git(ctx, root, nil, message+"\n", append([]string{"commit", "-q", "-F", "-", "--only", "--"}, paths...)...); err != nil {
		if len(fresh) > 0 {
			_, _ = git(ctx, root, nil, "", append([]string{"rm", "-q", "--cached", "--"}, fresh...)...)
		}
		return "", err
	}
	e.Changed()
	return gitLine(ctx, root, "rev-parse", "--short", "HEAD")
}
