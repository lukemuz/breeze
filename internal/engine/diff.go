package engine

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Compare a single reviewed file to its tracked version. Read the raw blob
// without running checkout filters, diff drivers, hooks or lazy network fetches.
func (e *Engine) Changes(ctx context.Context, folder, path string) (Preview, error) {
	p, err := e.Projects.Get(folder)
	if err != nil {
		return Preview{}, errRoot
	}
	preview, err := e.Preview(folder, path)
	if err != nil || preview.Revision == "" {
		return Preview{}, errFile
	}
	gitDir := filepath.Join(p.Root, ".git")
	missing := errors.New("no comparison available. Choose a tracked text file in a Git repository")
	if st, err := os.Lstat(gitDir); err != nil || !st.IsDir() {
		return Preview{}, missing
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "--no-lazy-fetch", "--no-replace-objects", "--git-dir="+gitDir, "cat-file", "blob", "HEAD:"+path)
	cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_ALLOW_PROTOCOL=", "GIT_OPTIONAL_LOCKS=0"}
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return Preview{}, missing
	}
	raw, err := io.ReadAll(io.LimitReader(out, 65537))
	out.Close()
	if cmd.Wait() != nil || err != nil || len(raw) > 65536 || !utf8.Valid(raw) || strings.ContainsRune(string(raw), 0) {
		return Preview{}, missing
	}
	preview.Diff = changedLines(string(raw), preview.Text)
	sum := sha256.Sum256([]byte(preview.Revision + "\n" + preview.Diff))
	preview.Revision = fmt.Sprintf("%x", sum)
	return preview, nil
}

// One contiguous hunk keeps memory and runtime linear even for a generated
// file. Preserve trailing newlines when detecting a change.
func changedLines(before, after string) string {
	if before == after {
		return "No changes relative to HEAD."
	}
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	for len(a) > start && len(b) > start && a[len(a)-1] == b[len(b)-1] {
		a = a[:len(a)-1]
		b = b[:len(b)-1]
	}
	var out strings.Builder
	fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", start+1, len(a)-start, start+1, len(b)-start)
	for _, v := range a[start:] {
		fmt.Fprintf(&out, "-%s\n", v)
	}
	for _, v := range b[start:] {
		fmt.Fprintf(&out, "+%s\n", v)
	}
	return out.String()
}
