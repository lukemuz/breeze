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

// changedLines compares a file with its earlier version.
func changedLines(before, after string) string {
	if before == after {
		return "No changes relative to HEAD."
	}
	return lineDiff(before, after)
}

// maxDiffCells bounds the comparison table. Larger changes show as one block.
const maxDiffCells = 4 << 20

// lineDiff lists changed lines with a little of what surrounds them.
func lineDiff(before, after string) string {
	const context = 3
	// The newline that ends both texts is not another, empty line.
	if (before == "" || strings.HasSuffix(before, "\n")) && (after == "" || strings.HasSuffix(after, "\n")) {
		before, after = strings.TrimSuffix(before, "\n"), strings.TrimSuffix(after, "\n")
	}
	lines := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(text, "\n")
	}
	a, b := lines(before), lines(after)
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	type row struct {
		mark byte
		text string
		a, b int
	}
	var rows []row
	for i := max(0, start-context); i < start; i++ {
		rows = append(rows, row{' ', a[i], i, i})
	}
	midA, midB := a[start:endA], b[start:endB]
	if len(midA)*len(midB) > maxDiffCells {
		for i, v := range midA {
			rows = append(rows, row{'-', v, start + i, start})
		}
		for i, v := range midB {
			rows = append(rows, row{'+', v, endA, start + i})
		}
	} else {
		// common[i*w+j] is how many lines the rest of both sides share.
		w := len(midB) + 1
		common := make([]int32, (len(midA)+1)*w)
		for i := len(midA) - 1; i >= 0; i-- {
			for j := len(midB) - 1; j >= 0; j-- {
				if midA[i] == midB[j] {
					common[i*w+j] = common[(i+1)*w+j+1] + 1
				} else {
					common[i*w+j] = max(common[(i+1)*w+j], common[i*w+j+1])
				}
			}
		}
		for i, j := 0, 0; i < len(midA) || j < len(midB); {
			switch {
			case i < len(midA) && j < len(midB) && midA[i] == midB[j]:
				rows = append(rows, row{' ', midA[i], start + i, start + j})
				i, j = i+1, j+1
			case j == len(midB) || i < len(midA) && common[(i+1)*w+j] >= common[i*w+j+1]:
				rows = append(rows, row{'-', midA[i], start + i, start + j})
				i++
			default:
				rows = append(rows, row{'+', midB[j], start + i, start + j})
				j++
			}
		}
	}
	for i := 0; i < context && endA+i < len(a); i++ {
		rows = append(rows, row{' ', a[endA+i], endA + i, endB + i})
	}
	var out strings.Builder
	for i := 0; i < len(rows); {
		// Skip to just before the next change, then run until a long
		// unchanged stretch.
		next := i
		for next < len(rows) && rows[next].mark == ' ' {
			next++
		}
		if next == len(rows) {
			break
		}
		from, to, quiet := max(i, next-context), next, 0
		for ; to < len(rows) && quiet <= 2*context; to++ {
			if rows[to].mark == ' ' {
				quiet++
			} else {
				quiet = 0
			}
		}
		to -= max(0, quiet-context)
		var oldLines, newLines int
		for _, r := range rows[from:to] {
			if r.mark != '+' {
				oldLines++
			}
			if r.mark != '-' {
				newLines++
			}
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", rows[from].a+1, oldLines, rows[from].b+1, newLines)
		for _, r := range rows[from:to] {
			fmt.Fprintf(&out, "%c%s\n", r.mark, r.text)
		}
		i = to
	}
	return out.String()
}
