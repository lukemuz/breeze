package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/inbox"
	"github.com/lukemuz/breeze/internal/workers"
	"github.com/lukemuz/luft"
	"github.com/lukemuz/luft/tools/clock"
	"github.com/lukemuz/luft/tools/web"
	"slices"
)

// webToolset returns web_fetch restricted to public addresses.
func (e *Engine) webToolset() luft.Toolset {
	return web.New(web.Config{Transport: e.WebTransport}).Toolset()
}

// buildChatToolset assembles the tools available in chat.
func (e *Engine) buildChatToolset(sessionID string, s config.Settings, selected ...connectors.Tool) luft.Toolset {
	folder := e.scope(sessionID)
	var bindings []luft.ToolBinding
	if folder == "" {
		bindings = append(bindings, e.rememberBinding(sessionID))
	} else {
		s.WorkspaceRoot = ""
		if p, err := e.Projects.Get(folder); err == nil && p.Root != "" {
			if root, err := e.linkedRoot(p.Root); err == nil && p.Root == root {
				s.WorkspaceRoot = root
			}
		}
	}
	hosted, search := e.webSearch(s)
	if search != nil {
		bindings = append(bindings, *search)
	}
	bindings = append(bindings, e.libraryBindings(sessionID)...)
	bindings = append(bindings, e.briefingBinding(sessionID))
	bindings = append(bindings, e.noteSaveBinding(sessionID), e.conversationBinding(sessionID), e.suggestionBinding(sessionID))
	bindings = append(bindings, e.chatMCP(sessionID, s, selected)...)
	bindings = append(bindings, e.skillBinding())
	bindings = append(bindings, e.followBinding(sessionID, s))
	bindings = append(bindings, e.artifactBindings(sessionID)...)

	// Enabled + installed CLI workers become approval-gated delegate tools.
	type workerIn struct {
		MCP     []string `json:"mcp"`
		Prompt  string   `json:"prompt"`
		WorkDir string   `json:"work_dir,omitempty"`
	}
	for _, info := range e.Workers.Detect(s) {
		if s.WorkspaceRoot == "" || !info.Enabled || !info.Installed {
			continue
		}
		workerInfo := info
		fields := []luft.Property{
			luft.String("prompt", "Clear, complete task instructions for the worker CLI", luft.Required()),
			luft.String("work_dir", "Optional sub-directory of the workspace to run in"),
		}
		if info.ShareReads && (info.ID == "claude" || info.ID == "codex") {
			var reads []any
			for _, t := range selected {
				if t.ReadOnly {
					reads = append(reads, t.ID)
				}
			}
			if len(reads) > 0 {
				fields = append(fields, luft.Array("mcp", "Only the exact tool IDs the worker needs for this job. Each shared read requires review.", luft.SchemaProperty{Type: "string", Enum: reads}))
			}
		}
		t, fn := luft.NewTypedTool(
			"delegate_"+workerInfo.ID,
			fmt.Sprintf("%s Runs in %s mode in the approved working directory.", workerInfo.Description, workerInfo.Mode),
			luft.Object(fields...),
			func(ctx context.Context, in workerIn) (string, error) {
				var shared string
				if len(in.MCP) > 0 {
					var err error
					shared, err = reviewReads(workerInfo.ID, s, selected, in.MCP)
					if err != nil {
						return "", err
					}
				}
				if folder != "" || workerInfo.RequireApproval || shared != "" {
					title := fmt.Sprintf("%s · %s · %s", workerInfo.ID, workerInfo.Mode, s.WorkspaceRoot) + shared
					if s.Provider == config.ProviderMock {
						title = "Demo simulation · " + title
					}
					raw, _ := json.Marshal(in)
					item, err := e.Approvals.Review(ctx, sessionID, "delegate_"+workerInfo.ID, title, raw, "prompt", func(prompt string) (string, error) {
						if strings.TrimSpace(prompt) == "" {
							return "", errors.New("enter a worker brief")
						}
						edited := in
						edited.Prompt = prompt
						b, err := json.Marshal(edited)
						return string(b), err
					})
					if err != nil {
						return "", err
					}
					if item.Status != approvals.StatusApproved {
						return "Worker request was not approved and was not executed", nil
					}
					if err = json.Unmarshal([]byte(item.Detail), &in); err != nil {
						return "", err
					}
				}
				if err := ctx.Err(); err != nil {
					return "", err
				}
				current := e.Settings.Get()
				if folder != "" {
					p, err := e.Projects.Get(folder)
					if err != nil || p.Root != s.WorkspaceRoot || !e.separateWorkspace(p.Root) {
						return "", errRoot
					}
					current.WorkspaceRoot = p.Root
				}
				if current.WorkspaceRoot != s.WorkspaceRoot || current.Workers[workerInfo.ID] != s.Workers[workerInfo.ID] || e.providerChanged(s) {
					return "", errors.New("worker settings changed. Request a new approval")
				}
				job, err := e.startWorkerJob(s, workerInfo.ID, in.Prompt, in.WorkDir, sessionID, s.Provider == config.ProviderMock, in.MCP...)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Dispatched background job %s on %s (%s mode, in %s). It runs asynchronously; tell the user briefly that %s is working on it and the report will appear in this conversation.", job.ID, workerInfo.Name, job.Mode, job.WorkDir, workerInfo.Name), nil
			},
		)
		bindings = append(bindings, luft.ToolBinding{
			Tool: t,
			Func: fn,
			Meta: luft.ToolMetadata{
				Source:               "worker:" + workerInfo.ID,
				Shell:                true,
				RequiresConfirmation: workerInfo.RequireApproval,
			},
		})
	}

	toolsets := []luft.Toolset{
		clock.New().Toolset(),
		e.webToolset(),
		luft.Tools(bindings...),
	}

	ts := luft.MustJoin(toolsets...).WithProviderTools(hosted...)

	return ts.Wrap(
		luft.WithPanicRecovery(),
		luft.WithResultLimit(24_000),
		luft.WithConfirmation(func(ctx context.Context, b luft.ToolBinding, input json.RawMessage) (bool, error) {
			// Worker review runs inside the typed handler so edits can
			// replace the brief without changing paths or granted reads.
			if strings.HasPrefix(b.Tool.Name, "delegate_") {
				return true, nil
			}
			if !b.Meta.RequiresConfirmation && !b.Meta.Destructive {
				return true, nil
			}
			title := fmt.Sprintf("Allow %s?", b.Tool.Name)
			return e.Approvals.Request(ctx, sessionID, b.Tool.Name, title, input)
		}),
	)
}

func (e *Engine) artifactBindings(session string) []luft.ToolBinding {
	type artListIn struct{}
	artListTool, artListFn := luft.NewTypedTool(
		"artifact_list",
		"List saved artifacts: small apps and pages such as trackers, planners, calculators and games.",
		luft.Object(),
		func(_ context.Context, _ artListIn) (string, error) {
			items, err := e.Artifacts.List()
			if err != nil {
				return "", err
			}
			items = slices.DeleteFunc(items, func(a artifacts.Meta) bool { return !e.artifactIn(session, a.Chat) })
			b, _ := json.MarshalIndent(items, "", "  ")
			return string(b), nil
		},
	)

	type artReadIn struct {
		Slug string `json:"slug"`
	}
	artReadTool, artReadFn := luft.NewTypedTool(
		"artifact_read",
		"Read an artifact's metadata, HTML source and persisted JSON data.",
		luft.Object(luft.String("slug", "Artifact slug", luft.Required())),
		func(_ context.Context, in artReadIn) (string, error) {
			art, err := e.Artifacts.Get(in.Slug)
			if err == nil && !e.artifactIn(session, art.Chat) {
				return "", errLibrary
			}
			if err != nil {
				return "", err
			}
			data, _ := e.Artifacts.GetData(in.Slug)
			out, _ := json.Marshal(map[string]any{"meta": art.Meta, "data": json.RawMessage(data), "html": art.HTML})
			return string(out), nil
		},
	)

	type artWriteIn struct {
		Slug          string `json:"slug"`
		Title         string `json:"title"`
		Description   string `json:"description,omitempty"`
		HTML          string `json:"html"`
		RefreshPrompt string `json:"refresh_prompt,omitempty"`
	}
	artWriteTool, artWriteFn := luft.NewTypedTool(
		"artifact_write",
		"Create an artifact, or replace all of its HTML. Use artifact_edit for a small change. Artifacts run in a sandbox with NO network access: inline all CSS and JS, no external scripts, fonts or images (data: URIs are fine). "+
			"For task views always use the shared data API `await breeze.getTasks()` (array of {line,text,due?,done}, empty until the user shares a note above the app) and `await breeze.setTaskDone(line, boolean)` (user confirmation required). Display task strings with textContent. Never duplicate shared tasks in app data. For app-specific state: `await breeze.getData()` returns the saved JSON object, `await breeze.setData(obj)` saves it, `await breeze.readMemory('profile')` requests approval for the user's profile as text. "+
			"Default style: responsive, readable on a phone, with CSS variables for both themes. The host sets data-theme=\"light\" or \"dark\" on <html>. Dark: #0d0e11 background, #15171c cards, #ececef text. Light: #f8f7f4 background, #ffffff cards, #26241d text. Accent #f59e0b, used sparingly. Write dates in words, not as 2027-01-31.",
		luft.Object(
			luft.String("slug", "Short URL-safe slug, e.g. trip-planner", luft.Required()),
			luft.String("title", "Human-readable title", luft.Required()),
			luft.String("description", "One-line summary"),
			luft.String("html", "Complete standalone HTML document", luft.Required()),
			luft.String("refresh_prompt", "Optional instructions for refreshing this artifact later"),
		),
		func(ctx context.Context, in artWriteIn) (string, error) {
			slug := artifacts.SanitizeSlug(cmp.Or(in.Slug, in.Title))
			if old, err := e.Artifacts.Get(slug); err == nil && !e.artifactIn(session, old.Chat) {
				return "", errLibrary
			}
			art, err := e.changeArtifact(ctx, session, slug, "html", func() (artifacts.Meta, error) {
				a, err := e.Artifacts.Put(artifacts.Meta{Slug: slug, Title: in.Title, Description: in.Description, RefreshPrompt: in.RefreshPrompt, Chat: session}, in.HTML)
				return a.Meta, err
			})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Saved artifact %q (slug=%s). The user can open it from this chat.", art.Title, art.Slug), nil
		},
	)

	type artEditIn struct {
		Slug  string           `json:"slug"`
		Edits []artifacts.Edit `json:"edits"`
	}
	text := func(about string) luft.SchemaProperty { return luft.SchemaProperty{Type: "string", Description: about} }
	artEditTool, artEditFn := luft.NewTypedTool(
		"artifact_edit",
		"Change parts of an artifact's HTML. Faster than artifact_write, and it leaves the rest alone. Read the artifact first unless its current HTML is in this conversation. Put everything one request needs into one call, because each call becomes a version the user can step back to.",
		luft.Object(
			luft.String("slug", "Artifact slug", luft.Required()),
			luft.Array("edits", "Replacements, made in order", luft.SchemaProperty{
				Type:     "object",
				Required: []string{"before", "after"},
				Properties: map[string]luft.SchemaProperty{
					"before": text("Exact text to replace. It must occur once."),
					"after":  text("Text to put in its place"),
				},
			}, luft.Required()),
		),
		func(ctx context.Context, in artEditIn) (string, error) {
			art, err := e.Artifacts.Get(in.Slug)
			if err == nil && !e.artifactIn(session, art.Chat) {
				return "", errLibrary
			}
			if err != nil {
				return "", errNoArtifact
			}
			html, err := artifacts.Apply(art.HTML, in.Edits)
			if err != nil {
				return "", err
			}
			if _, err := e.changeArtifact(ctx, session, in.Slug, "html", func() (artifacts.Meta, error) {
				a, err := e.Artifacts.Put(artifacts.Meta{Slug: in.Slug, Chat: session}, html)
				return a.Meta, err
			}); err != nil {
				return "", err
			}
			return fmt.Sprintf("Changed artifact %q.", in.Slug), nil
		},
	)

	type artDataWriteIn struct {
		Slug string          `json:"slug"`
		Data json.RawMessage `json:"data"`
	}
	artDataWriteTool, artDataWriteFn := luft.NewTypedTool(
		"artifact_data_write",
		"Replace an artifact's persisted JSON state without rewriting its HTML.",
		luft.Object(
			luft.String("slug", "Artifact slug", luft.Required()),
			luft.String("data", "JSON object (as a string) to persist", luft.Required()),
		),
		func(ctx context.Context, in artDataWriteIn) (string, error) {
			raw := in.Data
			var asStr string
			if err := json.Unmarshal(raw, &asStr); err == nil && json.Valid([]byte(asStr)) {
				raw = json.RawMessage(asStr)
			}
			art, err := e.Artifacts.Get(in.Slug)
			if err == nil && !e.artifactIn(session, art.Chat) {
				return "", errLibrary
			}
			if err != nil {
				return "", errNoArtifact
			}
			if _, err := e.changeArtifact(ctx, session, in.Slug, "data", func() (artifacts.Meta, error) {
				return art.Meta, e.Artifacts.PutData(in.Slug, raw)
			}); err != nil {
				return "", err
			}
			return fmt.Sprintf("Updated data for artifact %q.", in.Slug), nil
		},
	)

	return []luft.ToolBinding{
		{Tool: artListTool, Func: artListFn, Meta: luft.ToolMetadata{Source: "artifacts", ReadOnly: true}},
		{Tool: artReadTool, Func: artReadFn, Meta: luft.ToolMetadata{Source: "artifacts", ReadOnly: true}},
		{Tool: artWriteTool, Func: artWriteFn, Meta: luft.ToolMetadata{Source: "artifacts", Filesystem: true}},
		{Tool: artEditTool, Func: artEditFn, Meta: luft.ToolMetadata{Source: "artifacts", Filesystem: true}},
		{Tool: artDataWriteTool, Func: artDataWriteFn, Meta: luft.ToolMetadata{Source: "artifacts", Filesystem: true}},
	}
}

var errNoArtifact = errors.New("no such artifact. Create it with artifact_write first")

// Worker job errors.
var (
	ErrWorkerDisabled  = errors.New("worker is disabled in Settings")
	ErrOutsideWorkdir  = errors.New("work_dir must be inside the workspace root")
	ErrNoWorkspaceRoot = errors.New("no workspace root configured")
)

// Keep the model's read-only file tools out of settings, sessions, notes
// and other Breeze storage, even when started from the home directory.
func (e *Engine) separateWorkspace(workspace string) bool {
	root, err := ResolveWorkDir(workspace, "")
	if err != nil {
		return false
	}
	data, err := ResolveWorkDir(e.DataDir, "")
	if err != nil {
		return false
	}
	for _, pair := range [][2]string{{root, data}, {data, root}} {
		rel, err := filepath.Rel(pair[0], pair[1])
		if err != nil || filepath.IsLocal(rel) {
			return false
		}
	}
	return true
}

// ResolveWorkDir returns an absolute directory inside workspaceRoot. Relative
// paths are taken relative to the root; symlinks are resolved before checking.
func ResolveWorkDir(workspaceRoot, workDir string) (string, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return "", ErrNoWorkspaceRoot
	}
	root, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	dir := strings.TrimSpace(workDir)
	if dir == "" {
		dir = root
	} else if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	dir = filepath.Clean(dir)
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	} else {
		return "", fmt.Errorf("work_dir %q: %w", workDir, err)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", ErrOutsideWorkdir
	}
	return dir, nil
}

// StartWorkerJob validates and launches a CLI worker job. originSession, when
// non-empty, receives the finished report in its chat history. Both chat
// delegation and Library use this path.
func (e *Engine) StartWorkerJob(workerID, prompt, workDir, originSession string) (workers.Job, error) {
	return e.startWorkerJob(e.Settings.Get(), workerID, prompt, workDir, originSession, false)
}
func (e *Engine) startWorkerJob(s config.Settings, workerID, prompt, workDir, originSession string, simulate bool, reads ...string) (workers.Job, error) {
	cfg, ok := s.Workers[workerID]
	if !ok || !cfg.Enabled {
		return workers.Job{}, fmt.Errorf("%w: %s", ErrWorkerDisabled, workerID)
	}
	if cfg.Mode == "" {
		cfg.Mode = config.WorkerModeReadOnly
	}
	dir, err := ResolveWorkDir(s.WorkspaceRoot, workDir)
	if err != nil {
		return workers.Job{}, err
	}
	name := workerID
	for _, spec := range workers.KnownSpecs {
		if spec.ID == workerID {
			name = spec.Name
		}
	}
	if len(reads) > 0 {
		if simulate {
			return workers.Job{}, errors.New("worker reads disabled in demo mode")
		}
		if _, err := e.Connections.Resolve(reads); err != nil {
			return workers.Job{}, err
		}
		return e.Workers.StartWithReads(workerID, prompt, dir, cfg, workers.Reads{Manager: e.Connections, IDs: reads}, func(job workers.Job, runErr error) { e.onWorkerJobDone(originSession, name, job, runErr) })
	}
	start := e.Workers.StartBackground
	if simulate {
		start = e.Workers.Simulate
	}
	return start(workerID, prompt, dir, cfg, func(job workers.Job, runErr error) {
		e.onWorkerJobDone(originSession, name, job, runErr)
	})
}

func (e *Engine) onWorkerJobDone(sessionID, workerName string, job workers.Job, runErr error) {
	var title, body string
	switch job.Status {
	case workers.JobDone:
		title = workerName + " finished"
		body = strings.TrimSpace(job.Summary)
		if body == "" {
			body = "(completed with empty output)"
		}
	case workers.JobCanceled:
		title = workerName + " canceled"
		body = "Job was canceled."
	default:
		title = workerName + " failed"
		body = job.Error
		if body == "" && runErr != nil {
			body = runErr.Error()
		}
	}
	if sessionID == "" {
		_, _ = e.Inbox.Add(inbox.Item{Kind: "job", Title: title, Body: body})
	} else {
		// Recorded as a clearly labeled report, not as the assistant's own words.
		text := fmt.Sprintf(jobReportMark+"%s, %s]\n\n%s", title, job.ID, body)
		_ = e.appendToChat(context.Background(), sessionID, luft.Message{
			Role:    luft.RoleAssistant,
			Content: []luft.ContentBlock{{Type: luft.TypeText, Text: text}},
		})
		e.tell(sessionID, title+"\n"+body)
	}
}

func reviewReads(worker string, s config.Settings, selected []connectors.Tool, ids []string) (string, error) {
	if s.Provider == config.ProviderMock || !s.Workers[worker].ShareReads || (worker != "claude" && worker != "codex") || len(ids) > 32 {
		return "", errors.New("Breeze tools are not enabled for this worker")
	}
	allowed := map[string]string{}
	for _, t := range selected {
		if t.ReadOnly {
			allowed[t.ID] = t.Label()
		}
	}
	var labels []string
	for _, id := range ids {
		label, ok := allowed[id]
		if !ok {
			return "", errors.New("worker tools must be selected reads from this chat")
		}
		labels = append(labels, label)
		delete(allowed, id)
	}
	return " · Allow this CLI to read for this job, including repeated queries. Results go to its provider. " + strings.Join(labels, ", "), nil
}
