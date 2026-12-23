package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/breeze/internal/notify"
	"github.com/lukemuz/luft"
)

// ErrBusy is returned when a chat turn is already running.
var ErrBusy = errors.New("Breeze is still working on the previous message")

type chatTurn struct {
	suggestion      *Suggestion
	cancel          context.CancelFunc
	draft, activity string
	dispatches      []ChatMessage
	// A retry hides everything between these messages until it finishes. The
	// reply between them returns if it fails.
	hideAfter, hideThrough string
	// outside is set once this turn has read text other people wrote.
	outside    bool
	remembered []memory.Change
}

// Only Breeze's successful delegate receipt can link a job to this chat.
// Call IDs, prompts and worker names can all repeat across turns.
var dispatchReceipt = regexp.MustCompile(`^Dispatched background job (job_[0-9a-f]{12}) on `)

func dispatchedJob(tool, output string) string {
	if strings.HasPrefix(tool, "delegate_") {
		if match := dispatchReceipt.FindStringSubmatch(output); match != nil {
			return match[1]
		}
	}
	return ""
}

// quietTool hides bookkeeping that has its own display or none.
func quietTool(name string) bool {
	return name == "skill_read" || name == "suggest_save" || name == "remember"
}

// activityFor says what a tool is doing in words a person would use.
func activityFor(tool string) string {
	switch {
	case quietTool(tool):
		return "Thinking…"
	case tool == "web_search":
		return "Searching the web…"
	case tool == "web_fetch":
		return "Reading a web page…"
	case tool == "conversation_search":
		return "Searching past chats…"
	case strings.HasPrefix(tool, "notebook_") || strings.HasPrefix(tool, "project_"):
		return "Looking through your notes…"
	case strings.HasPrefix(tool, "goal_"):
		return "Checking your goals…"
	case strings.HasPrefix(tool, "mcp_"):
		return "Using a connected service…"
	}
	return "Working…"
}

// chatRecorder streams tool activity for chat turns.
type chatRecorder struct {
	engine    *Engine
	sessionID string
	lastModel *luft.Message
	turn      *chatTurn
}

func (r *chatRecorder) Record(_ context.Context, ev luft.Event) {
	switch ev.Type {
	case luft.EventModelResponse:
		r.lastModel = ev.Message
	case luft.EventToolCallStart:
		r.engine.mu.Lock()
		r.turn.outside = r.turn.outside || readsOutside(ev.ToolName)
		text := activityFor(ev.ToolName)
		r.turn.activity = text
		r.engine.mu.Unlock()
		r.engine.publish(WireEvent{Type: "tool_start", SessionID: r.sessionID, ToolName: ev.ToolName, Text: text, Detail: string(ev.ToolInput)})
	case luft.EventToolCallEnd:
		r.engine.mu.Lock()
		r.turn.activity = ""
		if id := dispatchedJob(ev.ToolName, ev.ToolOutput); !ev.IsError && id != "" {
			r.turn.dispatches = append(r.turn.dispatches, ChatMessage{
				ID: id, Role: "activity", ToolName: ev.ToolName, Target: id, Body: "Dispatched · " + ev.ToolName,
			})
		}
		r.engine.mu.Unlock()
		r.engine.publish(WireEvent{Type: "tool_end", SessionID: r.sessionID, ToolName: ev.ToolName})
	}
}

// IsBusy reports whether a chat turn is running.
func (e *Engine) IsBusy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.turns) > 0
}

func (e *Engine) SessionBusy(id string) bool {
	if id == "" {
		id = MainSession
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.turns[id] != nil
}

// StartChat acknowledges an asynchronous turn only once the user message
// has passed validation and is durably stored. There is one reservation for
// both synchronous and asynchronous callers.
func (e *Engine) StartChat(ctx context.Context, sessionID, text string, tools ...string) error {
	return e.StartChatRequest(ctx, ChatRequest{SessionID: sessionID, Text: text, Tools: tools})
}

// StartChatRequest starts an asynchronous turn with optional attachments.
func (e *Engine) StartChatRequest(ctx context.Context, req ChatRequest) error {
	accepted := make(chan error, 1)
	go func() { _, _ = e.sendMessage(ctx, req, accepted) }()
	return <-accepted
}

// SendMessage runs one streaming user turn in sessionID (default "main").
func (e *Engine) SendMessage(ctx context.Context, sessionID, text string, tools ...string) (ChatMessage, error) {
	return e.sendMessage(ctx, ChatRequest{SessionID: sessionID, Text: text, Tools: tools}, nil)
}

// SendChatRequest runs one synchronous streaming turn with optional attachments.
func (e *Engine) SendChatRequest(ctx context.Context, req ChatRequest) (ChatMessage, error) {
	return e.sendMessage(ctx, req, nil)
}

func (e *Engine) sendMessage(ctx context.Context, req ChatRequest, accepted chan error) (_ ChatMessage, turnErr error) {
	defer func() {
		if accepted != nil {
			accepted <- turnErr
		}
	}()
	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = MainSession
	}
	ids := req.Tools
	var userMsg luft.Message
	var err error
	if !req.Retry && req.Edit == "" {
		if userMsg, err = buildUserMessage(ctx, req.Text, req.Attachments); err != nil {
			return ChatMessage{}, err
		}
	}
	if req.Model.Provider != "" {
		if err := e.checkChoice(req.Model); err != nil {
			return ChatMessage{}, err
		}
	}

	stored, err := e.chat(ctx, sessionID)
	if err != nil {
		return ChatMessage{}, err
	}
	started := time.Now()
	turnCtx, cancel := context.WithCancel(ctx)
	turn := &chatTurn{cancel: cancel, activity: "Thinking…", outside: len(req.Attachments) > 0}
	e.mu.Lock()
	if e.turns[sessionID] != nil {
		e.mu.Unlock()
		cancel()
		return ChatMessage{}, ErrBusy
	}
	e.turns[sessionID] = turn
	e.mu.Unlock()

	defer func() {
		cancel()
		e.mu.Lock()
		delete(e.turns, sessionID)
		e.mu.Unlock()
		e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})
	}()

	fail := func(err error) (ChatMessage, error) {
		msg := modelProblem(err)
		if errors.Is(err, context.Canceled) {
			msg = "Stopped."
		}
		e.publish(WireEvent{Type: "turn_error", SessionID: sessionID, Text: msg})
		return ChatMessage{}, err
	}

	// Fail before saving anything so the user's text isn't silently consumed.
	choice := req.Model
	if choice.Provider == "" {
		choice = stored.Model
	}
	cfg := choice.Apply(e.Settings.Get())
	recorder := &chatRecorder{engine: e, sessionID: sessionID, turn: turn}
	client, _, err := e.clientFor(cfg, recorder, chatReply, false)
	if err != nil {
		return fail(err)
	}

	if len(ids) > 0 && cfg.Provider == config.ProviderMock {
		return fail(errors.New("choose a real model before enabling external tools"))
	}
	selected, err := e.Connections.ChatTools(ids, cfg.Provider != config.ProviderMock)
	if err != nil {
		return fail(err)
	}
	system := e.chatPromptFor(cfg) + libraryPrompt
	tools := e.buildChatToolset(sessionID, cfg, selected...)

	e.sessionMu.Lock()
	base, err := e.beginTurn(turnCtx, turn, sessionID, req, userMsg, tools)
	e.sessionMu.Unlock()
	if err != nil {
		return fail(err)
	}
	if accepted != nil {
		accepted <- nil
		accepted = nil
	}
	history := make([]luft.Message, len(base.path))
	for i, m := range base.path {
		history[i] = m.Message
	}
	prior := condensedIn(base.path, base.Condensed)
	e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})

	limit, images := e.chatLimit(turnCtx, cfg)
	// Notes may use up to a third of the room for conversation.
	background := e.noteContext(base.Notes, limit*4/3)
	system += background
	limit -= len(background) / 4
	if !images {
		history = withoutImages(history)
	}
	history, shortened := e.fitHistory(turnCtx, cfg, history, prior, limit, func() {
		e.mu.Lock()
		turn.activity = "Condensing earlier messages…"
		e.mu.Unlock()
		e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})
	})
	if err := turnCtx.Err(); err != nil {
		return fail(err)
	}

	agent := luft.Agent{
		Client:  client,
		System:  system,
		Tools:   tools,
		Context: luft.ContextManager{MaxTokens: limit, KeepRecent: 20, TokenCounter: countTokens},
		MaxIter: 10,
	}

	onToken := func(b luft.ContentBlock) {
		if b.Type != luft.TypeText || b.Text == "" {
			return
		}
		e.mu.Lock()
		turn.draft += b.Text
		turn.activity = ""
		e.mu.Unlock()
		e.publish(WireEvent{Type: "token", SessionID: sessionID, Text: b.Text})
	}

	// Keep complete request/result pairs even if a later model call fails or
	// context trimming drops earlier messages. Never save a half-issued call.
	var newTurns []luft.Message
	surfaces := map[string]string{}
	saveResults := func(results []luft.ToolResult) {
		if recorder.lastModel != nil {
			errIDs := map[string]bool{}
			for _, r := range results {
				if r.IsError {
					errIDs[r.ToolUseID] = true
				}
			}
			for _, call := range recorder.lastModel.Content {
				if call.Type != luft.TypeToolUse || errIDs[call.ID] {
					continue
				}
				if call.Name == "notebook_read" || call.Name == "goal_read" {
					var link struct{ ID string }
					if json.Unmarshal(call.Input, &link) == nil && link.ID != "" {
						surfaces[call.ID] = link.ID
					}
				}
			}
			request, receipt := storedExchange(*recorder.lastModel, results)
			newTurns = append(newTurns, request, receipt)
			recorder.lastModel = nil
		}
	}
	result, stepErr := agent.StepStream(turnCtx, history, onToken, saveResults)
	if stepErr != nil && len(newTurns) == 0 && len(tools.ProviderTools) > 0 && searchProblem(stepErr) {
		// Answer with Breeze's own search instead.
		e.refuseSearch(cfg)
		agent.Tools = e.buildChatToolset(sessionID, cfg, selected...)
		result, stepErr = agent.StepStream(turnCtx, history, onToken, saveResults)
	}
	if stepErr == nil && recorder.lastModel != nil {
		newTurns = append(newTurns, *recorder.lastModel)
	}
	if stepErr != nil && len(newTurns) == 0 {
		return fail(stepErr)
	}

	replies := make([]chats.Message, len(newTurns))
	model := e.resolved(cfg)
	for i, m := range newTurns {
		replies[i].Message = m
		if m.Role == luft.RoleAssistant {
			replies[i].Model = &model
		}
	}
	last := &replies[len(replies)-1]
	last.Surfaces = surfaces
	if stepErr == nil && turn.suggestion != nil && result.FinalText() != "" {
		last.Suggestion = turn.suggestion
	}
	e.sessionMu.Lock()
	replies, err = e.finishTurn(context.WithoutCancel(turnCtx), base, replies, shortened, turn.remembered)
	e.sessionMu.Unlock()
	if err != nil {
		return fail(err)
	}
	if stepErr != nil {
		return fail(stepErr)
	}

	reply := ChatMessage{
		ID:        replies[len(replies)-1].ID,
		Role:      "assistant",
		Body:      result.FinalText(),
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	e.publish(WireEvent{Type: "turn_done", SessionID: sessionID, Text: reply.Body})
	if reply.Body != "" && time.Since(started) >= longTurn && !e.watched() {
		title := "Your answer is ready"
		if c, err := e.chat(context.WithoutCancel(turnCtx), sessionID); err == nil && c.Name() != "" {
			title = c.Name()
		}
		e.push(notify.Message{Title: title, Body: oneLine(reply.Body, 200), Path: chatPath(sessionID)})
	}
	return reply, nil
}

// longTurn is how long an answer takes before someone who left the app is
// told that it is ready. A variable for tests.
var longTurn = 20 * time.Second

// turnBase is the conversation a turn answers, up to the user's message.
type turnBase struct {
	chats.Chat
	path []chats.Message
	// from is the chat's last message when the turn began.
	from string
}

// beginTurn saves the user's message, or finds the one to answer again.
func (e *Engine) beginTurn(ctx context.Context, turn *chatTurn, session string, req ChatRequest, msg luft.Message, tools luft.Toolset) (turnBase, error) {
	c, err := e.chat(ctx, session)
	if err != nil {
		return turnBase{}, err
	}
	base := turnBase{Chat: c, from: c.Head}
	if base.path, err = e.Chats.Messages(ctx, c.Head); err != nil {
		return base, err
	}
	parent := c.Head
	var details chats.Details
	switch {
	case req.Retry:
		// Nothing changes until there is a new reply.
		user := len(base.path) - 1
		for user >= 0 && !isUserTurn(base.path[user].Message) {
			user--
		}
		if user < 0 {
			return base, ErrRetry
		}
		if err := retryable(base.path[user+1:], tools); err != nil {
			return base, err
		}
		base.path = base.path[:user+1]
		e.mu.Lock()
		turn.hideAfter, turn.hideThrough = base.path[user].ID, c.Head
		e.mu.Unlock()
		return base, nil
	case req.Edit != "":
		at, edited, err := editedTurn(base.path, req.Edit, req.Text, tools)
		if err != nil {
			return base, err
		}
		msg, parent = edited, base.path[at].Parent
		details.Remembered = base.path[at].Remembered
		base.path = base.path[:at]
	}
	added, err := e.Chats.Append(ctx, c.ID, parent, c.Head, chats.Message{Message: msg, Details: details})
	if err != nil {
		return base, err
	}
	base.path = append(base.path[:len(base.path):len(base.path)], added...)
	base.from = added[0].ID
	return base, nil
}

func (e *Engine) finishTurn(ctx context.Context, base turnBase, replies []chats.Message, short condensed, remembered []memory.Change) ([]chats.Message, error) {
	last, question := replies[len(replies)-1], base.path[len(base.path)-1]
	if len(remembered) > 0 {
		// Kept with the question, because the change outlives this reply.
		question.Remembered = append(question.Remembered, remembered...)
		if err := e.Chats.SetDetails(ctx, question.ID, question.Details); err != nil {
			return nil, err
		}
	}
	if err := e.Chats.Update(ctx, base.ID, func(c *chats.Chat) error {
		if short.Text != "" {
			c.Condensed = chats.Condensed{Through: base.path[short.Through-1].ID, Text: short.Text}
		}
		if last.Suggestion != nil {
			c.Offered = append(c.Offered, fingerprint(*last.Suggestion))
			c.Offered = c.Offered[max(0, len(c.Offered)-32):]
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return e.Chats.Append(ctx, base.ID, question.ID, base.from, replies...)
}

// CancelChat affects only the requested session.
func (e *Engine) CancelChat(id string) bool {
	if id == "" {
		id = MainSession
	}
	e.mu.Lock()
	turn := e.turns[id]
	e.mu.Unlock()
	if turn == nil {
		return false
	}
	turn.cancel()
	return true
}

// Messages returns flattened UI chat messages plus live streaming state.
func (e *Engine) Messages(ctx context.Context, sessionID string) ([]ChatMessage, bool, string, string) {
	if sessionID == "" {
		sessionID = MainSession
	}
	c, err := e.chat(ctx, sessionID)
	if err != nil {
		return []ChatMessage{}, false, "", ""
	}
	path, err := e.Chats.Messages(ctx, c.Head)
	if err != nil {
		return []ChatMessage{}, false, "", ""
	}
	versions, _ := e.Chats.Versions(ctx, c.ID)
	e.mu.Lock()
	if turn := e.turns[sessionID]; turn != nil && turn.hideAfter != "" {
		index := func(id string) int { return slices.IndexFunc(path, func(m chats.Message) bool { return m.ID == id }) }
		// Once the new reply is saved, the old one is no longer in the path.
		if from, to := index(turn.hideAfter), index(turn.hideThrough); from >= 0 && to > from {
			path = slices.Delete(path, from+1, to+1)
		}
	}
	e.mu.Unlock()
	out := e.flatten(path, versions)
	e.mu.Lock()
	defer e.mu.Unlock()
	if turn := e.turns[sessionID]; turn != nil {
		// The model may still be streaming or waiting for another approval.
		// The full exchange enters history only when this turn is saved.
		for _, dispatch := range turn.dispatches {
			if !slices.ContainsFunc(out, func(m ChatMessage) bool { return m.ID == dispatch.ID }) {
				out = append(out, dispatch)
			}
		}
		return out, true, turn.draft, turn.activity
	}
	return out, false, "", ""
}

// flatten turns stored messages into rows for the screen. versions maps a
// message to the alternatives that follow it.
func (e *Engine) flatten(path []chats.Message, versions map[string][]string) []ChatMessage {
	out := []ChatMessage{}
	surfaces := map[string]string{}
	for _, m := range path {
		maps.Copy(surfaces, m.Surfaces)
	}
	undone := e.undoneChanges()
	among := func(id, parent string) *Versions {
		if ids := versions[parent]; len(ids) > 1 {
			return &Versions{IDs: ids, Current: slices.Index(ids, id)}
		}
		return nil
	}
	receipt := -1 // The row showing what this turn remembered.
	// Match results in message order. Call IDs need only be unique within a turn.
	pending := map[string]int{}
	var names map[string]string
	var gmailDraft string
	for idx, msg := range path {
		at := ""
		if !msg.At.IsZero() {
			at = msg.At.Format(time.RFC3339Nano)
		}
		if msg.Role == luft.RoleUser {
			body, atts := splitUserMessage(msg.Message)
			if body != "" || len(atts) > 0 {
				row := ChatMessage{ID: msg.ID, Role: msg.Role, CreatedAt: at, Body: body, Attachments: atts}
				if isUserTurn(msg.Message) {
					receipt = -1
					for _, c := range msg.Remembered {
						c.Undone = undone[c.ID]
						row.Remembered = append(row.Remembered, c)
						receipt = len(out)
					}
					row.Versions = among(msg.ID, msg.Parent)
					if idx+1 < len(path) {
						row.Replies = among(path[idx+1].ID, msg.ID)
					}
				}
				out = append(out, row)
			}
		} else if msg.Text != "" {
			row := ChatMessage{ID: msg.ID, Role: msg.Role, Body: msg.Text, CreatedAt: at, Model: msg.Model}
			if msg.Suggestion != nil && e.suggestionCurrent(*msg.Suggestion) {
				row.Suggestion = msg.Suggestion
			}
			out = append(out, row)
			if receipt >= 0 {
				out[len(out)-1].Remembered, out[receipt].Remembered = out[receipt].Remembered, nil
				receipt = len(out) - 1
			}
		}
		for bIdx, blk := range msg.Content {
			if blk.Type == luft.TypeToolResult {
				if i, ok := pending[blk.ToolUseID]; ok {
					status := "Done · "
					if blk.IsError {
						status = "Declined or failed · "
						out[i].ToolError = true
						out[i].Target = ""
					} else if gmailDraft != "" && out[i].ToolName == gmailDraft {
						// The remote adapter requires a Gmail-issued receipt.
						status = "Draft saved, no email sent · "
					} else if out[i].ToolName == "notebook_propose" {
						status = "Saved · "
						_, _ = fmt.Sscanf(blk.Content, "Saved note %s", &out[i].Target)
					} else if out[i].ToolName == "goal_create" {
						// The goal ID comes from Breeze's own tool result.
						_, _ = fmt.Sscanf(blk.Content, "Created goal %s", &out[i].Target)
					} else if id := dispatchedJob(out[i].ToolName, blk.Content); id != "" {
						status = "Dispatched · "
						out[i].ID, out[i].Target = id, id
					}
					out[i].Body = status + strings.TrimPrefix(out[i].Body, "Requested · ")
					delete(pending, blk.ToolUseID)
				}
			}
			if blk.Type == luft.TypeToolUse && !quietTool(blk.Name) {
				label := blk.Name
				if strings.HasPrefix(label, "mcp_") {
					if names == nil {
						names = map[string]string{}
						_, servers, _ := e.Connections.Snapshot()
						for _, s := range servers {
							for _, t := range s.Tools {
								names[t.ID] = t.Label()
								if s.Remote && s.ID == "@gmail" && t.Name == "create_draft" {
									gmailDraft = t.ID
								}
							}
						}
					}
					if names[label] != "" {
						label = names[label]
					} else {
						label = "External tool (access changed)"
					}
				}
				var target string
				switch blk.Name {
				case "briefing_read":
					label = "Check Today"
				case "notebook_propose":
					label = "Notebook change"
				case "notebook_read":
					label = "Read note"
					if id := surfaces[blk.ID]; id != "" {
						if _, err := e.chatNote(id); err == nil {
							target = id
						}
					}
				case "web_search":
					label = "Search the web"
				case "web_fetch":
					label = "Read web page"
				case "memory_append":
					label = "Update About me"
				case "conversation_search":
					label = "Search conversations"
				case "notebook_search":
					label = "Search notes"
				case "project_read":
					label = "Read project"
				case "project_search":
					label = "Search projects"
				case "goal_read":
					label = "Read goal"
					if id := surfaces[blk.ID]; id != "" {
						if g, err := e.Goals.Get(id); err == nil && e.chatGoalVisible(g) {
							target = id
						}
					}
				case "goal_update", "goal_answer", "goal_run", "artifact_read", "artifact_write", "artifact_data_write":
					switch blk.Name {
					case "goal_answer":
						label = "Answer goal"
					case "goal_run":
						label = "Run goal check"
					case "artifact_read":
						label = "Read dashboard"
					}
					var link struct{ Slug, ID string }
					if json.Unmarshal(blk.Input, &link) == nil {
						if strings.HasPrefix(blk.Name, "goal_") {
							if g, err := e.Goals.Get(link.ID); err == nil && e.chatGoalVisible(g) {
								target = link.ID
							}
						} else {
							target = link.Slug
						}
					}
				}
				pending[blk.ID] = len(out)
				out = append(out, ChatMessage{
					ID:       fmt.Sprintf("tool-%s-%d", msg.ID, bIdx+1),
					Role:     "activity",
					ToolName: blk.Name, Target: target,
					Body: "Requested · " + label,
				})
			}
		}
	}
	return out
}

// RefreshArtifact asks Breeze to refresh an artifact using its refresh_prompt.
// It returns ErrBusy immediately if a chat turn is running.
func (e *Engine) RefreshArtifact(ctx context.Context, slug, customPrompt string) error {
	art, err := e.Artifacts.Get(slug)
	if err != nil {
		return err
	}
	if e.SessionBusy(MainSession) {
		return ErrBusy
	}
	instruction := strings.TrimSpace(customPrompt)
	if instruction == "" {
		instruction = art.RefreshPrompt
	}
	if instruction == "" {
		instruction = fmt.Sprintf("Refresh the %q artifact using my latest memory and any relevant live information.", art.Title)
	}
	prompt := fmt.Sprintf("Please refresh my artifact %q (slug: %s).\nInstructions: %s\nRead it first with artifact_read, then update its data (artifact_data_write) or HTML (artifact_write).", art.Title, art.Slug, instruction)
	return e.StartChat(ctx, MainSession, prompt, []string{}...)
}
