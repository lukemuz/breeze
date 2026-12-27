package engine

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lukemuz/luft"
)

// Coding agents name their tools differently. These say what each one did in
// the same words, whichever model did it.

type toolArgs struct {
	Path     string `json:"path"`
	FilePath string `json:"file_path"`
	Pattern  string `json:"pattern"`
	Command  string `json:"command"`
	Content  string `json:"content"`
	Diff     string `json:"diff"`
	Old      string `json:"old_string"`
	New      string `json:"new_string"`
	URL      string `json:"url"`
	Folder   string `json:"folder"`
	Query    string `json:"query"`
	Prompt   string `json:"description"`
	Edits    []struct {
		Old string `json:"old_string"`
		New string `json:"new_string"`
	} `json:"edits"`
}

func (a toolArgs) file() string {
	if a.FilePath != "" {
		return a.FilePath
	}
	return a.Path
}

// step describes one tool call on files or the shell. doing is shown while it
// runs and done afterwards. Both are empty for other tools.
func step(name string, input json.RawMessage) (doing, done string) {
	var a toolArgs
	_ = json.Unmarshal(input, &a)
	file := oneLine(shortPath(a.file()), 120)
	say := func(doing, done, what string) (string, string) {
		if what == "" {
			return doing + "…", done
		}
		return doing + " " + what + "…", done + " " + what
	}
	switch name {
	case "read_file", "file_info", "Read", "NotebookRead":
		return say("Reading", "Read", file)
	case "list_directory", "LS":
		if file == "" || file == "." {
			file = "the folder"
		}
		return say("Looking in", "Looked in", file)
	case "Glob":
		return say("Finding", "Found", oneLine(a.Pattern, 120))
	case "Grep":
		return say("Searching for", "Searched for", oneLine(a.Pattern, 120))
	case editTool, "Edit", "MultiEdit", "NotebookEdit":
		return say("Changing", "Changed", file)
	case writeTool, "Write":
		return say("Writing", "Wrote", file)
	case runTool, "Bash":
		return say("Running", "Ran", oneLine(a.Command, 160))
	case workTool:
		return say("Opening", "Started working in", oneLine(a.Folder, 120))
	case "WebFetch":
		return say("Reading", "Read", oneLine(a.URL, 160))
	case "WebSearch":
		return say("Searching the web for", "Searched the web for", oneLine(a.Query, 160))
	case "Task", "Agent":
		return say("Working on", "Worked on", oneLine(a.Prompt, 160))
	}
	return "", ""
}

// shortPath leaves out the way to a project, which is the same for every file.
func shortPath(path string) string {
	path = filepath.ToSlash(path)
	parts := strings.Split(path, "/")
	if strings.HasPrefix(path, "/") && len(parts) > 4 {
		return "…/" + strings.Join(parts[len(parts)-3:], "/")
	}
	return path
}

// Detail is what a tool call changed or printed.
type Detail struct {
	Diff   string `json:"diff,omitempty"`
	Output string `json:"output,omitempty"`
}

const maxDetail = 40 << 10

// detail returns nothing for calls whose description says it all.
func detail(name string, input json.RawMessage, result string) Detail {
	var a toolArgs
	_ = json.Unmarshal(input, &a)
	var d Detail
	switch name {
	case editTool:
		_, d.Diff, _ = strings.Cut(result, "\n")
	case writeTool, "Write":
		if _, diff, ok := strings.Cut(result, "\n"); ok && name == writeTool {
			d.Diff = diff // It replaced an earlier version.
		} else if a.Content != "" {
			d.Diff = addedLines(a.Content)
		}
	case "Edit", "MultiEdit":
		d.Diff = a.Diff
		if a.Old != "" || a.New != "" {
			d.Diff += lineDiff(a.Old, a.New)
		}
		for _, e := range a.Edits {
			d.Diff += lineDiff(e.Old, e.New)
		}
	case runTool, "Bash":
		d.Output = "$ " + a.Command + "\n" + result
	}
	d.Diff, d.Output = clip(d.Diff, maxDetail), clip(d.Output, maxDetail)
	return d
}

func hasDetail(name string) bool {
	switch name {
	case editTool, writeTool, runTool, "Edit", "MultiEdit", "Write", "Bash":
		return true
	}
	return false
}

// ActivityDetail returns what one tool call in a chat changed or printed.
func (e *Engine) ActivityDetail(ctx context.Context, session, id string) (Detail, error) {
	missing := errors.New("this step is no longer available")
	rest, ok := strings.CutPrefix(id, "tool-")
	at := strings.LastIndex(rest, "-")
	if !ok || at < 0 {
		return Detail{}, missing
	}
	block, err := strconv.Atoi(rest[at+1:])
	if err != nil {
		return Detail{}, missing
	}
	c, err := e.chat(ctx, session)
	if err != nil {
		return Detail{}, err
	}
	path, err := e.Chats.Messages(ctx, c.Head)
	if err != nil {
		return Detail{}, err
	}
	for i, m := range path {
		if m.ID != rest[:at] || block < 1 || block > len(m.Content) || m.Content[block-1].Type != luft.TypeToolUse {
			continue
		}
		call := m.Content[block-1]
		for _, later := range path[i+1:] {
			for _, b := range later.Content {
				if b.Type == luft.TypeToolResult && b.ToolUseID == call.ID {
					return detail(call.Name, call.Input, b.Content), nil
				}
			}
			if later.Role == luft.RoleAssistant {
				break
			}
		}
		return detail(call.Name, call.Input, ""), nil
	}
	return Detail{}, missing
}
