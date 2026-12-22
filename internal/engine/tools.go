package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/connectors"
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
		"Read the user's pinned Profile & Preferences document (key: profile).",
		luft.Object(luft.String("key", "Memory document key (profile)", luft.Enum("profile"))),
		func(_ context.Context, x in) (string, error) {
			key := x.Key
			if key == "" {
				key = "profile"
			}
			doc, err := e.Memory.Get(key)
			if err != nil {
				return "", err
			}
			return doc.Content, nil
		},
	)
	return luft.ToolBinding{Tool: t, Func: fn, Meta: luft.ToolMetadata{Source: "memory", ReadOnly: true}}
}

// buildChatToolset assembles the tools available in chat.
func (e *Engine) buildChatToolset(sessionID string, s config.Settings, selected ...connectors.Tool) luft.Toolset {

	type memAppendIn struct {
		Key  string `json:"key"`
		Note string `json:"note"`
	}
	memAppendTool, memAppendFn := luft.NewTypedTool(
		"memory_append",
		"Append an enduring user preference or standing fact to Profile & Preferences (key: profile). Put tasks, decisions and project notes in the Notebook via notebook_propose instead.",
		luft.Object(
			luft.String("key", "Memory document key (profile)", luft.Enum("profile")),
			luft.String("note", "Concise bullet text to append to profile", luft.Required()),
		),
		func(_ context.Context, in memAppendIn) (string, error) {
			key := in.Key
			if key == "" {
				key = "profile"
			}
			doc, err := e.Memory.AppendLine(key, in.Note)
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
	if isGeneralChat(sessionID) {
		bindings = append(bindings, e.libraryBindings()...)
		bindings = append(bindings, e.briefingBinding())
		bindings = append(bindings, e.noteProposalBinding(sessionID), e.conversationBinding(sessionID), e.suggestionBinding(sessionID))
	}
	bindings = append(bindings, e.chatMCP(sessionID, s, selected)...)
	bindings = append(bindings, e.skillBinding())
	bindings = append(bindings, e.goalChatBindings(sessionID, selected)...)
	bindings = append(bindings, e.artifactBindings()...)

	// Enabled + installed CLI workers become approval-gated delegate tools.
	type workerIn struct {
		MCP     []string `json:"mcp"`
		Prompt  string   `json:"prompt"`
		WorkDir string   `json:"work_dir,omitempty"`
	}
	for _, info := range e.Workers.Detect(s) {
		if !info.Enabled || !info.Installed {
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
			fmt.Sprintf("%s Runs in %s mode inside the workspace (%s).", workerInfo.Description, workerInfo.Mode, s.WorkspaceRoot),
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
				if workerInfo.RequireApproval || shared != "" {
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
				if !e.sessionAllowed(sessionID) {
					return "", ErrSession
				}
				current := e.Settings.Get()
				if current.WorkspaceRoot != s.WorkspaceRoot || current.Workers[workerInfo.ID] != s.Workers[workerInfo.ID] || current.Provider != s.Provider {
					return "", errors.New("worker settings changed. Request a new approval")
				}
				job, err := e.startWorkerJob(s, workerInfo.ID, in.Prompt, in.WorkDir, sessionID, s.Provider == config.ProviderMock, in.MCP...)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Dispatched background job %s on %s (%s mode, in %s). It runs asynchronously; tell the user briefly that %s is working on it and the report will appear in this conversation and in Library → Goals → CLI jobs.", job.ID, workerInfo.Name, job.Mode, job.WorkDir, workerInfo.Name), nil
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
	if e.separateWorkspace(s.WorkspaceRoot) {
		if ws, err := workspace.NewReadOnly(workspace.Config{Root: s.WorkspaceRoot}); err == nil {
			toolsets = append(toolsets, ws.Toolset())
		}
	}
	ts := luft.MustJoin(toolsets...)

	return ts.Wrap(
		luft.WithPanicRecovery(),
		luft.WithResultLimit(24_000),
		luft.WithConfirmation(func(ctx context.Context, b luft.ToolBinding, input json.RawMessage) (bool, error) {
			review := false
			switch b.Tool.Name {
			case "memory_append", "goal_create", "goal_update", "goal_answer", "goal_run", "artifact_read", "artifact_write", "artifact_data_write":
				review = s.Provider != config.ProviderMock || b.Tool.Name == "goal_create" && hasNoteLink(input)
			}
			// Worker review runs inside the typed handler so edits can
			// replace the brief without changing paths or granted reads.
			if strings.HasPrefix(b.Tool.Name, "delegate_") {
				return true, nil
			}
			if !review && !b.Meta.RequiresConfirmation && !b.Meta.Destructive {
				return true, nil
			}
			title := fmt.Sprintf("Allow %s?", b.Tool.Name)
			if b.Tool.Name == "goal_create" {
				var request struct {
					NoteID  string `json:"note_id"`
					MCP     []string
					DailyAt string `json:"daily_at"`
				}
				if err := json.Unmarshal(input, &request); err != nil {
					return false, err
				}
				title = "Create a recurring goal?"
				if request.DailyAt != "" {
					if _, ok := goals.DailyTime(request.DailyAt, time.Now(), time.Local); !ok {
						return false, errors.New("daily time must be HH:MM")
					}
					title = "Check daily at " + request.DailyAt + " (" + time.Local.String() + ")?"
				}
				if request.NoteID != "" {
					n, err := e.goalChatNote(sessionID, request.NoteID)
					if err != nil {
						return false, err
					}
					title += " · Share the full note “" + n.Title + "” with the goal’s model on every check"
				}
				for _, id := range request.MCP {
					idx := slices.IndexFunc(selected, func(t connectors.Tool) bool { return t.ID == id })
					if idx < 0 {
						return false, errors.New("tool not granted to this chat")
					}
					t := selected[idx]
					mode := "ask each time"
					if t.ReadOnly {
						mode = "read on every check"
					}
					title += " · " + t.Label() + " (" + mode + ")"
				}
			}
			if b.Tool.Name == "goal_answer" || b.Tool.Name == "goal_run" {
				var req struct {
					ID string `json:"id"`
				}
				if json.Unmarshal(input, &req) == nil && req.ID != "" {
					if g, err := e.Goals.Get(req.ID); err == nil && e.chatGoalVisible(sessionID, g) {
						if b.Tool.Name == "goal_answer" {
							title = fmt.Sprintf("Answer %q?", g.Title)
						} else {
							title = fmt.Sprintf("Run a check for %q now?", g.Title)
						}
					}
				}
			}
			return e.Approvals.Request(ctx, sessionID, b.Tool.Name, title, input)
		}),
	)
}

// goalChatBindings lets chat create and manage goals.
func (e *Engine) goalChatBindings(sessionID string, selected []connectors.Tool) []luft.ToolBinding {
	allowed := map[string]bool{}
	var ids []any
	for _, t := range selected {
		allowed[t.ID] = true
		ids = append(ids, t.ID)
	}
	toolItems := luft.SchemaProperty{Type: "string", Enum: []any{goals.ToolWeb, goals.ToolMemory}}

	type createIn struct {
		Project    string   `json:"project"`
		NoteID     string   `json:"note_id"`
		DailyAt    string   `json:"daily_at"`
		MCP        []string `json:"mcp"`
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
			luft.String("project", "Original project key to group this goal with related work."),
			luft.String("note_id", "With permission, link a shared note so each check can read it and propose updates. Uses its project."),
			luft.String("objective", "What to achieve or watch, specific enough to act on without the conversation", luft.Required()),
			luft.String("done_when", "When the goal is finished (omit for ongoing monitoring)"),
			luft.String("check_every", "How often to check, e.g. 30m, 6h, 1d (default 1h)"),
			luft.String("daily_at", "For a daily check such as a morning briefing, use local 24-hour HH:MM instead of check_every. First runs at the next occurrence."),
			luft.Array("tools", "Use web for public web_fetch, memory for shared memory. Defaults to web if no note or MCP tools are linked.", toolItems),
			luft.Array("mcp", "Selected MCP tool IDs to grant to this recurring goal. Use exact names from this chat only.", luft.SchemaProperty{Type: "string", Enum: ids}),
		),
		func(_ context.Context, in createIn) (string, error) {
			every, err := goals.ParseInterval(in.CheckEvery)
			if err != nil {
				return "", err
			}
			tools := in.Tools
			if tools == nil && len(in.MCP) == 0 && in.NoteID == "" {
				tools = []string{goals.ToolWeb}
			}
			for _, id := range in.MCP {
				if !allowed[id] {
					return "", errors.New("the user has not granted that tool to this chat")
				}
			}
			if in.NoteID != "" {
				n, err := e.goalChatNote(sessionID, in.NoteID)
				if err != nil {
					return "", err
				}
				in.Project = n.Project
			}
			if len(in.Project) > 120 || strings.ContainsAny(in.Project, "\r\n") {
				return "", errors.New("invalid project key")
			}
			input := goals.Goal{
				Project: strings.TrimSpace(in.Project), NoteID: in.NoteID,
				DailyAt: in.DailyAt, MCP: in.MCP,
				Title:       in.Title,
				Objective:   in.Objective,
				DoneWhen:    in.DoneWhen,
				Tools:       tools,
				MinInterval: goals.Duration(every),
				CreatedBy:   "assistant",
			}
			if err := e.ValidateGoal(input); err != nil {
				return "", err
			}
			g, err := e.Goals.Create(input)
			if err != nil {
				return "", err
			}
			e.publish(WireEvent{Type: "state_changed", GoalID: g.ID})
			schedule := "every " + g.MinInterval.Human()
			if g.DailyAt != "" {
				schedule = "daily at " + g.DailyAt
			}
			return fmt.Sprintf("Created goal %s %q (checks %s). Results appear in Today. Manage it in Library → Goals.", g.ID, g.Title, schedule), nil
		},
	)

	type listIn struct{}
	listTool, listFn := luft.NewTypedTool(
		"goal_list",
		"List the user's goals with status, last outcome, open questions and next check.",
		luft.Object(),
		func(_ context.Context, _ listIn) (string, error) {
			type row struct {
				ID               string `json:"id"`
				Title            string `json:"title"`
				Status           string `json:"status"`
				LastOutcome      string `json:"last_outcome,omitempty"`
				LastSummary      string `json:"last_summary,omitempty"`
				Question         string `json:"question,omitempty"`
				HasPendingAction bool   `json:"has_pending_action,omitempty"`
				HasGap           bool   `json:"has_gap,omitempty"`
				NextRun          string `json:"next_run,omitempty"`
			}
			var rows []row
			for _, g := range e.Goals.List() {
				if !e.chatGoalVisible(sessionID, g) {
					continue
				}
				r := row{
					ID:               g.ID,
					Title:            g.Title,
					Status:           string(g.Status),
					HasPendingAction: g.Status == goals.StatusWaiting && g.Action != nil,
					HasGap:           g.LastGap != nil,
				}
				if !g.PrivateContext() {
					if g.LastRun != nil {
						r.LastOutcome = string(g.LastRun.Outcome)
						r.LastSummary = oneLine(g.LastRun.Summary, 200)
					}
					if g.Status == goals.StatusNeedsUser {
						r.Question = oneLine(g.Question, 240)
					}
				}
				if g.Status == goals.StatusActive {
					r.NextRun = g.NextRunAt.Local().Format("2006-01-02 15:04")
				}
				rows = append(rows, r)
			}
			if len(rows) == 0 {
				return "No visible goals.", nil
			}
			b, _ := json.MarshalIndent(rows, "", "  ")
			return string(b), nil
		},
	)

	type readGoalIn struct {
		ID          string `json:"id"`
		NotesOffset int    `json:"notes_offset"`
	}
	readGoalTool, readGoalFn := luft.NewTypedTool(
		"goal_read",
		"Inspect a visible goal's status, schedule, open question, pending action, coverage gap, working notes and recent runs.",
		luft.Object(
			luft.String("id", "Goal id (g_...)", luft.Required()),
			luft.Integer("notes_offset", "Character offset into working notes (from next_notes_offset)."),
		),
		func(_ context.Context, in readGoalIn) (string, error) {
			g, err := e.Goals.Get(in.ID)
			if err != nil || !e.chatGoalVisible(sessionID, g) {
				return "", errors.New("goal unavailable")
			}
			type runBrief struct {
				ID       string   `json:"id"`
				Trigger  string   `json:"trigger"`
				Outcome  string   `json:"outcome"`
				At       string   `json:"at"`
				Summary  string   `json:"summary,omitempty"`
				Error    string   `json:"error,omitempty"`
				Evidence []string `json:"evidence,omitempty"`
			}
			type detail struct {
				ID               string             `json:"id"`
				Title            string             `json:"title"`
				Status           string             `json:"status"`
				Project          string             `json:"project,omitempty"`
				Objective        string             `json:"objective"`
				DoneWhen         string             `json:"done_when,omitempty"`
				Schedule         string             `json:"schedule"`
				Running          bool               `json:"running,omitempty"`
				NextRun          string             `json:"next_run,omitempty"`
				HasPendingAction bool               `json:"has_pending_action,omitempty"`
				ActionKind       string             `json:"action_kind,omitempty"`
				Question         string             `json:"question,omitempty"`
				LastGap          *goals.CoverageGap `json:"last_gap,omitempty"`
				Notes            string             `json:"notes,omitempty"`
				NextNotesOffset  int                `json:"next_notes_offset,omitempty"`
				RecentRuns       []runBrief         `json:"recent_runs,omitempty"`
			}
			schedule := "every " + g.MinInterval.Human()
			if g.DailyAt != "" {
				schedule = "daily at " + g.DailyAt
			}
			d := detail{
				ID:               g.ID,
				Title:            g.Title,
				Status:           string(g.Status),
				Project:          g.Project,
				Objective:        g.Objective,
				DoneWhen:         g.DoneWhen,
				Schedule:         schedule,
				Running:          e.Runner.IsRunning(g.ID),
				HasPendingAction: g.Status == goals.StatusWaiting && g.Action != nil,
				LastGap:          g.LastGap,
			}
			if g.Status == goals.StatusActive {
				d.NextRun = g.NextRunAt.Local().Format("2006-01-02 15:04")
			}
			if !g.PrivateContext() {
				if g.Status == goals.StatusNeedsUser {
					d.Question = g.Question
				}
				if d.HasPendingAction {
					d.ActionKind = g.Action.Kind
				}
				if notes, err := e.Goals.Notes(g.ID); err == nil && strings.TrimSpace(notes) != "" {
					chunk, next, err := page([]rune(notes), in.NotesOffset, 3000)
					if err != nil {
						return "", err
					}
					d.Notes = string(chunk)
					d.NextNotesOffset = next
				}
				if runs, err := e.Goals.Runs(g.ID, goals.RecentRuns); err == nil {
					for _, r := range runs {
						rb := runBrief{
							ID:      r.ID,
							Trigger: r.Trigger,
							Outcome: string(r.Outcome),
							At:      r.FinishedAt.Local().Format("2006-01-02 15:04"),
							Summary: oneLine(r.Summary, 240),
							Error:   oneLine(r.Error, 200),
						}
						for _, ev := range r.Evidence {
							if ev.Error != "" {
								rb.Evidence = append(rb.Evidence, ev.URL+" (error: "+oneLine(ev.Error, 100)+")")
							} else if ev.URL != "" {
								rb.Evidence = append(rb.Evidence, ev.URL)
							}
						}
						d.RecentRuns = append(d.RecentRuns, rb)
					}
				}
			}
			b, err := json.Marshal(d)
			return string(b), err
		},
	)

	type answerGoalIn struct {
		ID     string `json:"id"`
		Answer string `json:"answer"`
	}
	answerGoalTool, answerGoalFn := luft.NewTypedTool(
		"goal_answer",
		"Answer an open question on a goal that needs the user, saving the answer and resuming it.",
		luft.Object(
			luft.String("id", "Goal id (g_...)", luft.Required()),
			luft.String("answer", "The user's answer to the goal's question", luft.Required()),
		),
		func(_ context.Context, in answerGoalIn) (string, error) {
			g, err := e.Goals.Get(in.ID)
			if err != nil || !e.chatGoalVisible(sessionID, g) {
				return "", errors.New("goal unavailable")
			}
			if err := e.Runner.Answer(g.ID, in.Answer); err != nil {
				return "", err
			}
			e.publish(WireEvent{Type: "state_changed", GoalID: g.ID})
			return fmt.Sprintf("Recorded your answer for goal %s %q and resumed it.", g.ID, g.Title), nil
		},
	)

	type runGoalIn struct {
		ID string `json:"id"`
	}
	runGoalTool, runGoalFn := luft.NewTypedTool(
		"goal_run",
		"Trigger an immediate check for a visible goal (respecting its daily budget).",
		luft.Object(
			luft.String("id", "Goal id (g_...)", luft.Required()),
		),
		func(_ context.Context, in runGoalIn) (string, error) {
			g, err := e.Goals.Get(in.ID)
			if err != nil || !e.chatGoalVisible(sessionID, g) {
				return "", errors.New("goal unavailable")
			}
			if err := e.Runner.RunNow(g.ID, "chat"); err != nil {
				return "", err
			}
			e.publish(WireEvent{Type: "state_changed", GoalID: g.ID})
			return fmt.Sprintf("Started a check for goal %s %q.", g.ID, g.Title), nil
		},
	)

	type updateIn struct {
		ID         string `json:"id"`
		Status     string `json:"status"`
		Objective  string `json:"objective"`
		DoneWhen   string `json:"done_when"`
		CheckEvery string `json:"check_every"`
		DailyAt    string `json:"daily_at"`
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
			luft.String("check_every", "New check interval, e.g. 2h. Clears the daily schedule."),
			luft.String("daily_at", "Replace the schedule with a daily local time (24-hour HH:MM)."),
			luft.String("note", "Information from the user to add to the goal's notes"),
		),
		func(_ context.Context, in updateIn) (string, error) {
			var every time.Duration
			if in.DailyAt != "" && in.CheckEvery != "" {
				return "", errors.New("choose a daily time or an interval")
			}
			if in.CheckEvery != "" {
				d, err := goals.ParseInterval(in.CheckEvery)
				if err != nil {
					return "", err
				}
				every = d
			}
			g, err := e.Goals.Update(in.ID, func(g *goals.Goal) error {
				if g.Locked() || !e.chatGoalVisible(sessionID, *g) || e.Runner.IsRunning(g.ID) {
					return errors.New("edit this goal in Goals after its run finishes")
				}
				if in.Status != "" && in.Status != "active" && in.Status != "paused" && in.Status != "done" {
					return errors.New("invalid goal status")
				}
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
				if in.DailyAt != "" {
					g.DailyAt = in.DailyAt
				}
				if every > 0 {
					g.DailyAt = ""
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
		{Tool: readGoalTool, Func: readGoalFn, Meta: luft.ToolMetadata{Source: "goals", ReadOnly: true}},
		{Tool: updateTool, Func: updateFn, Meta: luft.ToolMetadata{Source: "goals"}},
		{Tool: answerGoalTool, Func: answerGoalFn, Meta: luft.ToolMetadata{Source: "goals"}},
		{Tool: runGoalTool, Func: runGoalFn, Meta: luft.ToolMetadata{Source: "goals"}},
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
			"For task views always use the shared data API `await breeze.getTasks()` (array of {line,text,due?,done}, empty until the user shares a note above the app) and `await breeze.setTaskDone(line, boolean)` (user confirmation required). Display task strings with textContent. Never duplicate shared tasks in app data. For app-specific state: `await breeze.getData()` returns the saved JSON object, `await breeze.setData(obj)` saves it, `await breeze.readMemory('profile')` requests approval for the user's profile as text. "+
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
			return fmt.Sprintf("Saved artifact %q (slug=%s). Open it in Library → Dashboards.", art.Title, art.Slug), nil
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
// delegation and the Goals page use this path.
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
