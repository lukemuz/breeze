package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/inbox"
	"github.com/lukemuz/breeze/internal/workers"
	"github.com/lukemuz/luft"
	"github.com/lukemuz/luft/tools/clock"
	"github.com/lukemuz/luft/tools/web"
	"github.com/lukemuz/luft/tools/workspace"
)

// webToolset returns web_fetch restricted to public addresses.
func (e *Engine) webToolset() luft.Toolset {
	return web.New(web.Config{Transport: e.WebTransport}).Toolset()
}

func (e *Engine) memoryReadBinding() luft.ToolBinding {
	type in struct {
		Key string `json:"key"`
	}
	t, fn := luft.NewTypedTool(
		"memory_read",
		"Read one of the user's plain-text memory files (profile, loops, or today).",
		luft.Object(luft.String("key", "Memory document key", luft.Required(), luft.Enum("profile", "loops", "today"))),
		func(_ context.Context, x in) (string, error) {
			doc, err := e.Memory.Get(x.Key)
			if err != nil {
				return "", err
			}
			return doc.Content, nil
		},
	)
	return luft.ToolBinding{Tool: t, Func: fn, Meta: luft.ToolMetadata{Source: "memory", ReadOnly: true}}
}

// buildChatToolset assembles the tools available in chat.
func (e *Engine) buildChatToolset(sessionID string) luft.Toolset {
	s := e.Settings.Get()

	type memAppendIn struct {
		Key  string `json:"key"`
		Note string `json:"note"`
	}
	memAppendTool, memAppendFn := luft.NewTypedTool(
		"memory_append",
		"Append a concise note or open loop to memory (profile, loops, or today).",
		luft.Object(
			luft.String("key", "Memory document key", luft.Required(), luft.Enum("profile", "loops", "today")),
			luft.String("note", "Concise bullet text to append", luft.Required()),
		),
		func(_ context.Context, in memAppendIn) (string, error) {
			doc, err := e.Memory.AppendLine(in.Key, in.Note)
			if err != nil {
				return "", err
			}
			e.publish(WireEvent{Type: "state_changed"})
			return fmt.Sprintf("Appended to %s (%d bytes total).", doc.Key, len(doc.Content)), nil
		},
	)

	bindings := []luft.ToolBinding{
		e.memoryReadBinding(),
		{Tool: memAppendTool, Func: memAppendFn, Meta: luft.ToolMetadata{Source: "memory", Filesystem: true}},
	}
	bindings = append(bindings, e.goalChatBindings()...)
	bindings = append(bindings, e.artifactBindings()...)

	// Enabled + installed CLI workers become approval-gated delegate tools.
	type workerIn struct {
		Prompt  string `json:"prompt"`
		WorkDir string `json:"work_dir,omitempty"`
	}
	for _, info := range e.Workers.Detect(s) {
		if !info.Enabled || !info.Installed {
			continue
		}
		workerInfo := info
		t, fn := luft.NewTypedTool(
			"delegate_"+workerInfo.ID,
			fmt.Sprintf("%s Runs in %s mode inside the workspace (%s).", workerInfo.Description, workerInfo.Mode, s.WorkspaceRoot),
			luft.Object(
				luft.String("prompt", "Clear, complete task instructions for the worker CLI", luft.Required()),
				luft.String("work_dir", "Optional sub-directory of the workspace to run in"),
			),
			func(_ context.Context, in workerIn) (string, error) {
				job, err := e.StartWorkerJob(workerInfo.ID, in.Prompt, in.WorkDir, sessionID)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Dispatched background job %s on %s (%s mode, in %s). It runs asynchronously; tell the user briefly that %s is working on it and the report will appear in Chat and Today.", job.ID, workerInfo.Name, job.Mode, job.WorkDir, workerInfo.Name), nil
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
	if s.WorkspaceRoot != "" {
		if ws, err := workspace.NewReadOnly(workspace.Config{Root: s.WorkspaceRoot}); err == nil {
			toolsets = append(toolsets, ws.Toolset())
		}
	}
	ts := luft.MustJoin(toolsets...)

	return ts.Wrap(
		luft.WithPanicRecovery(),
		luft.WithResultLimit(24_000),
		luft.WithConfirmation(func(ctx context.Context, b luft.ToolBinding, input json.RawMessage) (bool, error) {
			if !b.Meta.RequiresConfirmation && !b.Meta.Destructive {
				return true, nil
			}
			return e.Approvals.Request(ctx, sessionID, b.Tool.Name, fmt.Sprintf("Allow %s?", b.Tool.Name), input)
		}),
	)
}

// goalChatBindings lets chat create and manage goals.
func (e *Engine) goalChatBindings() []luft.ToolBinding {
	toolItems := luft.SchemaProperty{Type: "string", Enum: []any{goals.ToolWeb, goals.ToolMemory}}

	type createIn struct {
		Title      string   `json:"title"`
		Objective  string   `json:"objective"`
		DoneWhen   string   `json:"done_when"`
		CheckEvery string   `json:"check_every"`
		Tools      []string `json:"tools"`
	}
	createTool, createFn := luft.NewTypedTool(
		"goal_create",
		"Create a goal: a standing responsibility Breeze keeps working on in the background and reports on in Today. Use it when the user wants something watched, followed up or worked on over time.",
		luft.Object(
			luft.String("title", "Short title", luft.Required()),
			luft.String("objective", "What to achieve or watch, specific enough to act on without the conversation", luft.Required()),
			luft.String("done_when", "When the goal is finished (omit for ongoing monitoring)"),
			luft.String("check_every", "How often to check, e.g. 30m, 6h, 1d (default 1h)"),
			luft.Array("tools", "Tools the goal may use (default: web)", toolItems),
		),
		func(_ context.Context, in createIn) (string, error) {
			every, err := goals.ParseInterval(in.CheckEvery)
			if err != nil {
				return "", err
			}
			tools := in.Tools
			if len(tools) == 0 {
				tools = []string{goals.ToolWeb}
			}
			g, err := e.Goals.Create(goals.Goal{
				Title:       in.Title,
				Objective:   in.Objective,
				DoneWhen:    in.DoneWhen,
				Tools:       tools,
				MinInterval: goals.Duration(every),
				CreatedBy:   "assistant",
			})
			if err != nil {
				return "", err
			}
			e.publish(WireEvent{Type: "state_changed", GoalID: g.ID})
			return fmt.Sprintf("Created goal %s %q (checks every %s, tools: %s). Its first run starts within a minute; results appear in Today.", g.ID, g.Title, g.MinInterval.Human(), strings.Join(g.Tools, ", ")), nil
		},
	)

	type listIn struct{}
	listTool, listFn := luft.NewTypedTool(
		"goal_list",
		"List the user's goals with status, last outcome and next check.",
		luft.Object(),
		func(_ context.Context, _ listIn) (string, error) {
			type row struct {
				ID, Title, Status, LastOutcome, LastSummary, NextRun string
			}
			var rows []row
			for _, g := range e.Goals.List() {
				r := row{ID: g.ID, Title: g.Title, Status: string(g.Status)}
				if g.LastRun != nil {
					r.LastOutcome = string(g.LastRun.Outcome)
					r.LastSummary = oneLine(g.LastRun.Summary, 200)
				}
				if g.Status == goals.StatusActive {
					r.NextRun = g.NextRunAt.Local().Format("2006-01-02 15:04")
				}
				rows = append(rows, r)
			}
			if len(rows) == 0 {
				return "No goals yet.", nil
			}
			b, _ := json.MarshalIndent(rows, "", "  ")
			return string(b), nil
		},
	)

	type updateIn struct {
		ID         string `json:"id"`
		Status     string `json:"status"`
		Objective  string `json:"objective"`
		DoneWhen   string `json:"done_when"`
		CheckEvery string `json:"check_every"`
		Note       string `json:"note"`
	}
	updateTool, updateFn := luft.NewTypedTool(
		"goal_update",
		"Update a goal: pause, resume, mark done, change its objective or schedule, or add a note from the user.",
		luft.Object(
			luft.String("id", "Goal id (g_...)", luft.Required()),
			luft.String("status", "New status", luft.Enum("active", "paused", "done")),
			luft.String("objective", "Replacement objective"),
			luft.String("done_when", "Replacement done-when criterion"),
			luft.String("check_every", "New check interval, e.g. 2h"),
			luft.String("note", "Information from the user to add to the goal's notes"),
		),
		func(_ context.Context, in updateIn) (string, error) {
			var every time.Duration
			if in.CheckEvery != "" {
				d, err := goals.ParseInterval(in.CheckEvery)
				if err != nil {
					return "", err
				}
				every = d
			}
			g, err := e.Goals.Update(in.ID, func(g *goals.Goal) error {
				if in.Status != "" {
					g.Status = goals.Status(in.Status)
					if g.Status == goals.StatusActive {
						g.Question = ""
						g.ConsecutiveErrors = 0
						g.NextRunAt = time.Now().UTC()
					}
				}
				if s := strings.TrimSpace(in.Objective); s != "" {
					g.Objective = s
				}
				if s := strings.TrimSpace(in.DoneWhen); s != "" {
					g.DoneWhen = s
				}
				if every > 0 {
					g.MinInterval = goals.Duration(every)
					if g.MaxInterval.D() < every {
						g.MaxInterval = goals.Duration(every)
					}
				}
				return nil
			})
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(in.Note) != "" {
				_ = e.Goals.AppendNotes(g.ID, time.Now().Format("2006-01-02 15:04")+" (from chat)", in.Note)
			}
			e.publish(WireEvent{Type: "state_changed", GoalID: g.ID})
			return fmt.Sprintf("Updated goal %s %q (status %s).", g.ID, g.Title, g.Status), nil
		},
	)

	return []luft.ToolBinding{
		{Tool: createTool, Func: createFn, Meta: luft.ToolMetadata{Source: "goals"}},
		{Tool: listTool, Func: listFn, Meta: luft.ToolMetadata{Source: "goals", ReadOnly: true}},
		{Tool: updateTool, Func: updateFn, Meta: luft.ToolMetadata{Source: "goals"}},
	}
}

func (e *Engine) artifactBindings() []luft.ToolBinding {
	type artListIn struct{}
	artListTool, artListFn := luft.NewTypedTool(
		"artifact_list",
		"List saved HTML artifacts (dashboards, trackers, planners).",
		luft.Object(),
		func(_ context.Context, _ artListIn) (string, error) {
			items, err := e.Artifacts.List()
			if err != nil {
				return "", err
			}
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
		"Create or replace a self-contained HTML artifact. Artifacts run in a sandbox with NO network access: inline all CSS and JS, no external scripts, fonts or images (data: URIs are fine). "+
			"Persist state with the injected API: `await breeze.getData()` returns the saved JSON object, `await breeze.setData(obj)` saves it, `await breeze.readMemory('loops'|'profile'|'today')` returns a memory document as text. "+
			"Default style: dark (#0d0e11 background, #14161b cards, #f59e0b accent), responsive.",
		luft.Object(
			luft.String("slug", "Short URL-safe slug, e.g. trip-planner", luft.Required()),
			luft.String("title", "Human-readable title", luft.Required()),
			luft.String("description", "One-line summary"),
			luft.String("html", "Complete standalone HTML document", luft.Required()),
			luft.String("refresh_prompt", "Optional instructions for refreshing this artifact later"),
		),
		func(_ context.Context, in artWriteIn) (string, error) {
			art, err := e.Artifacts.Put(artifacts.Meta{
				Slug:          in.Slug,
				Title:         in.Title,
				Description:   in.Description,
				RefreshPrompt: in.RefreshPrompt,
			}, in.HTML)
			if err != nil {
				return "", err
			}
			e.publish(WireEvent{Type: "artifact_updated", Text: art.Title, Detail: art.Slug})
			return fmt.Sprintf("Saved artifact %q (slug=%s). The user can open it in Artifacts.", art.Title, art.Slug), nil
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
		func(_ context.Context, in artDataWriteIn) (string, error) {
			raw := in.Data
			var asStr string
			if err := json.Unmarshal(raw, &asStr); err == nil && json.Valid([]byte(asStr)) {
				raw = json.RawMessage(asStr)
			}
			if err := e.Artifacts.PutData(in.Slug, raw); err != nil {
				return "", err
			}
			e.publish(WireEvent{Type: "artifact_updated", Detail: in.Slug})
			return fmt.Sprintf("Updated data for artifact %q.", in.Slug), nil
		},
	)

	return []luft.ToolBinding{
		{Tool: artListTool, Func: artListFn, Meta: luft.ToolMetadata{Source: "artifacts", ReadOnly: true}},
		{Tool: artReadTool, Func: artReadFn, Meta: luft.ToolMetadata{Source: "artifacts", ReadOnly: true}},
		{Tool: artWriteTool, Func: artWriteFn, Meta: luft.ToolMetadata{Source: "artifacts", Filesystem: true}},
		{Tool: artDataWriteTool, Func: artDataWriteFn, Meta: luft.ToolMetadata{Source: "artifacts", Filesystem: true}},
	}
}

// Worker job errors.
var (
	ErrWorkerDisabled  = errors.New("worker is disabled in Settings")
	ErrOutsideWorkdir  = errors.New("work_dir must be inside the workspace root")
	ErrNoWorkspaceRoot = errors.New("no workspace root configured")
)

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
// delegation and the Goals page use this path.
func (e *Engine) StartWorkerJob(workerID, prompt, workDir, originSession string) (workers.Job, error) {
	s := e.Settings.Get()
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
	return e.Workers.StartBackground(workerID, prompt, dir, cfg, func(job workers.Job, runErr error) {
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
	_, _ = e.Inbox.Add(inbox.Item{Kind: "job", Title: title, Body: body})

	if sessionID != "" {
		// Recorded as a clearly labeled report, not as the assistant's own words.
		text := fmt.Sprintf("[Background job report: %s, %s]\n\n%s", title, job.ID, body)
		_ = e.appendToSession(context.Background(), sessionID, luft.Message{
			Role:    luft.RoleAssistant,
			Content: []luft.ContentBlock{{Type: luft.TypeText, Text: text}},
		})
		e.publish(WireEvent{Type: "state_changed", SessionID: sessionID, Text: title})
	}
}
