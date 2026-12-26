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
	"sync"
	"time"
	"unicode/utf16"

	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/breeze/internal/workers"
	"github.com/lukemuz/luft"
)

// ErrBusy is returned when a chat turn is already running.
var ErrBusy = errors.New("Breeze is still working on the previous message")

type chatTurn struct {
	libraryAgent    *nativeLibrary
	target          string
	folder          string
	revisionMu      sync.Mutex
	revisions       map[string]string
	sources         map[string]string
	suggestion      *Suggestion
	cancel          context.CancelCauseFunc
	done            chan struct{}
	draft, activity string
	dispatches      []ChatMessage
	// A retry hides everything between these messages until it finishes. The
	// reply between them returns if it fails.
	hideAfter, hideThrough string
	// outside is set once this turn has read text other people wrote.
	outside    bool
	remembered []memory.Change
	saves      []chats.Saved
	// tools are the connected tools chosen for this turn.
	tools []string

	// wake is set when Breeze started this turn itself.
	wake  bool
	quiet *quiet
	// scheduled is set once the model chose when to look again.
	scheduled bool
	// acted is set once this turn changed something, or the user approved
	// that it may.
	acted   bool
	touched time.Time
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
	return name == "skill_read" || name == "suggest_save" || name == "remember" || name == "follow_up" || name == "stay_quiet"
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
	case tool == "artifact_write" || tool == "artifact_edit":
		return "Working on the artifact…"
	case tool == saveTool || tool == "artifact_data_write":
		return "Saving…"
	case strings.HasPrefix(tool, "notebook_") || strings.HasPrefix(tool, "project_"):
		return "Looking through your notes…"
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
	r.engine.mu.Lock()
	r.turn.touched = time.Now()
	r.engine.mu.Unlock()
	switch ev.Type {
	case luft.EventModelResponse:
		r.lastModel = ev.Message
	case luft.EventToolCallStart:
		r.engine.mu.Lock()
		r.turn.outside = r.turn.outside || readsOutside(ev.ToolName)
		text := activityFor(ev.ToolName)
		r.turn.activity = text
		r.engine.mu.Unlock()
		if r.turn.wake {
			return
		}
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
		if r.turn.wake {
			return
		}
		r.engine.publish(WireEvent{Type: "tool_end", SessionID: r.sessionID, ToolName: ev.ToolName})
	}
}

// IsBusy reports whether a chat turn is running.
func (e *Engine) IsBusy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.turns) > 0
}

// SessionBusy reports whether a chat is answering. A check Breeze started
// itself gives way to the user, so it does not count.
func (e *Engine) SessionBusy(id string) bool {
	if id == "" {
		id = MainSession
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.turns[id].busy()
}

func (t *chatTurn) busy() bool { return t != nil && (!t.wake || t.acted) }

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
	if req.wake != nil {
		userMsg = wakeMessage(req.wake.follow, req.wake.due, req.wake.now)
	} else if !req.Retry && req.Edit == "" {
		if userMsg, err = buildUserMessage(ctx, req.Text, req.Attachments); err != nil {
			return ChatMessage{}, err
		}
	}
	if req.Model.Provider != "" && req.wake == nil {
		if err := e.checkChoice(ctx, req.Model); err != nil {
			return ChatMessage{}, err
		}
	}

	stored, err := e.chat(ctx, sessionID)
	if err != nil {
		return ChatMessage{}, err
	}
	started := time.Now()
	turnCtx, cancel := context.WithCancelCause(ctx)
	turn := &chatTurn{folder: stored.Folder, sources: map[string]string{}, revisions: map[string]string{}, cancel: cancel, done: make(chan struct{}), activity: "Thinking…", outside: len(req.Attachments) > 0, tools: ids, wake: req.wake != nil, touched: started}
	for {
		e.mu.Lock()
		if e.turns[sessionID] == nil {
			e.turns[sessionID] = turn
			e.mu.Unlock()
			break
		}
		e.mu.Unlock()
		if turn.wake || !e.interrupt(sessionID) {
			cancel(nil)
			return ChatMessage{}, ErrBusy
		}
	}

	defer func() {
		cancel(nil)
		e.mu.Lock()
		delete(e.turns, sessionID)
		e.mu.Unlock()
		close(turn.done)
		e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})
	}()

	fail := func(err error) (ChatMessage, error) {
		if turn.wake {
			if cause := context.Cause(turnCtx); cause != nil {
				err = cause
			}
			return ChatMessage{}, err
		}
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
	if req.wake != nil && req.wake.follow.Model.Provider != "" {
		f := req.wake.follow
		if f.Target != "" {
			n, err := e.attachable(f.Target)
			if err != nil || n.Project != f.Folder || !n.InChat() {
				_ = e.changeFollow(sessionID, func(f *chats.Follow) { f.Paused = true })
				return fail(errors.New("the selected document is unavailable. Review this check before resuming"))
			}
			req.Work = &Work{Note: n.ID, Revision: n.Revision, Folder: f.Folder, Destination: f.Model, Shared: true}
		}
		if f.Folder != stored.Folder || !slices.Equal(f.Notes, stored.Notes) || !slices.Equal(f.Allowed, stored.Allowed) || e.resolved(cfg) != f.Model {
			_ = e.changeFollow(sessionID, func(f *chats.Follow) { f.Paused = true })
			return fail(errors.New("the original model or permissions changed. Review this check before resuming"))
		}
	}
	focus, err := e.prepareWork(turnCtx, turn, stored, req, e.resolved(cfg))
	if err != nil {
		return fail(err)
	}
	if req.Artifact != "" {
		if art, err := e.Artifacts.Get(req.Artifact); err != nil || !e.artifactIn(sessionID, art.Meta) {
			return fail(errLibrary)
		}
	}
	recorder := &chatRecorder{engine: e, sessionID: sessionID, turn: turn}
	var client *luft.Client
	var native *workers.ChatAgent
	var library nativeLibrary
	var dir string
	if cfg.Provider.IsCLI() {
		if turn.wake || req.Artifact != "" || len(ids) > 0 {
			return fail(errors.New("choose a built-in provider for background checks, artifacts or connected tools"))
		}
		native, err = e.Workers.ChatAgent(cfg)
		if err == nil {
			dir, err = e.nativeDir(sessionID)
		}
	} else {
		client, _, err = e.clientFor(cfg, recorder, chatReply, turn.wake)
	}
	if err != nil {
		return fail(err)
	}

	selected, err := e.Connections.ChatTools(ids, true)
	if err != nil {
		return fail(err)
	}
	var system string
	if native == nil {
		system = e.chatPromptFor(cfg) + libraryPrompt + focus
	} else {
		library, err = e.nativeLibrary(stored.Folder)
		if err != nil {
			return fail(err)
		}
		if len(library.links) > 0 {
			e.mu.Lock()
			turn.libraryAgent = &library
			e.mu.Unlock()
		}
		if req.Work != nil && req.Work.AgentWorkspace != (library.workspace != "") {
			return fail(errors.New("project access changed. Refresh the chat before sending"))
		}
		system = e.basePrompt(true) + focus
	}
	if stored.Folder != "" {
		system += fmt.Sprintf("\nThis conversation belongs to folder %q. Keep its decisions here and cite the relevant note titles. Never put folder details in global memory.\n", e.Projects.DisplayPath(stored.Folder))
	}
	if native == nil {
		system += followPrompt + followContext(stored.Follow)
	} else {
		system += library.prompt()
		if library.workspace != "" {
			dir = library.workspace
		}
	}
	iterations := 10
	buildTools := func() luft.Toolset {
		if native != nil {
			return luft.Toolset{}
		}
		ts := e.buildChatToolset(sessionID, cfg, selected...)
		if req.Retry && req.Model.Provider != "" {
			ts.Bindings = slices.DeleteFunc(ts.Bindings, func(b luft.ToolBinding) bool { return !b.Meta.ReadOnly })
		}
		if turn.wake {
			ts = e.wakeTools(ts, turn)
		}
		return ts
	}
	if turn.wake {
		system += wakePrompt
		iterations = 20
	}
	tools := buildTools()

	limit, images := e.chatLimit(turnCtx, cfg)
	if !images && (native != nil || req.Work != nil) && slices.ContainsFunc(userMsg.Content, func(b luft.ContentBlock) bool { return b.Type == luft.TypeImage }) {
		return fail(errors.New("this model cannot read images. Pick a vision model or remove the photo"))
	}
	if len(focus) > limit*2 {
		return fail(errors.New("choose a smaller file or a model with more context"))
	}
	limit -= len(focus) / 4
	attached := stored.Notes
	if req.Work != nil && req.Work.Note != "" {
		turn.target = req.Work.Note
		attached = append([]string{req.Work.Note}, attached...)
	}
	background, err := e.liveNotes(turn, attached, limit*4/3)
	if err != nil {
		return fail(err)
	}
	if req.Work != nil && req.Work.References != nil {
		for key, v := range turn.sources {
			if strings.HasPrefix(key, "note:") && req.Work.References[strings.TrimPrefix(key, "note:")] != v {
				return fail(errors.New("shared documents changed. Review the current context before sending"))
			}
		}
		for id, v := range req.Work.References {
			if turn.sources["note:"+id] != v {
				return fail(errLibrary)
			}
		}
	}
	e.sessionMu.Lock()
	base, err := e.beginTurn(turnCtx, turn, stored, req, userMsg, tools)
	e.sessionMu.Unlock()
	if err != nil {
		return fail(err)
	}
	if req.RequestID != "" {
		defer func() { _ = e.Chats.FinishDelivery(context.WithoutCancel(ctx), req.RequestID, turnErr != nil) }()
	}
	if accepted != nil {
		accepted <- nil
		accepted = nil
	}
	history := make([]luft.Message, len(base.path))
	for i, m := range base.path {
		history[i] = m.Message
	}
	system += undoneNotice(base.path) + e.openArtifact(req.Artifact)
	prior := condensedIn(base.path, base.Condensed)
	e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})

	system += background
	limit -= len(background) / 4
	if !images {
		history = withoutImages(history)
	}
	shortened := prior
	if native != nil {
		history = prior.view(history)
	} else if turn.wake {
		// A check needs what was said last, not all of a long conversation.
		limit = min(limit, wakeLimit)
		history = prior.view(history)
	} else {
		history, shortened = e.fitHistory(turnCtx, cfg, history, prior, limit, func() {
			e.mu.Lock()
			turn.activity = "Condensing earlier messages…"
			e.mu.Unlock()
			e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})
		})
	}
	if err := turnCtx.Err(); err != nil {
		return fail(err)
	}

	agent := luft.Agent{
		Client:  client,
		System:  system,
		Tools:   tools,
		Context: luft.ContextManager{MaxTokens: limit, KeepRecent: 20, TokenCounter: countTokens},
		MaxIter: iterations,
	}

	position := 0
	onToken := func(b luft.ContentBlock) {
		if b.Type == luft.TypeToolUse && b.Name != "" {
			// Writing a whole artifact takes a while before it is saved.
			if text := activityFor(b.Name); text != "Working…" {
				e.mu.Lock()
				turn.activity = text
				e.mu.Unlock()
				e.publish(WireEvent{Type: "tool_start", SessionID: sessionID, ToolName: b.Name, Text: text})
			}
			return
		}
		// A check may still decide to say nothing.
		if b.Type != luft.TypeText || b.Text == "" || turn.wake {
			return
		}
		e.mu.Lock()
		turn.draft += b.Text
		turn.activity = ""
		e.mu.Unlock()
		for _, r := range b.Text {
			position += utf16.RuneLen(r)
		}
		e.publish(WireEvent{Type: "token", SessionID: sessionID, Text: b.Text, Position: position})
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
				if call.Name == "notebook_read" {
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
	var said string
	var stepErr error
	var session *chats.NativeSession
	if native != nil {
		said, session, stepErr = e.nativeTurn(turnCtx, native, dir, e.resolved(cfg), base, req, history, system, &library, onToken)
		if stepErr == nil {
			newTurns = append(newTurns, luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{{Type: luft.TypeText, Text: said}}})
		}
	} else {
		var result luft.LoopResult
		result, stepErr = agent.StepStream(turnCtx, history, onToken, saveResults)
		if stepErr != nil && len(newTurns) == 0 && len(tools.ProviderTools) > 0 && searchProblem(stepErr) {
			// Answer with Breeze's own search instead.
			e.refuseSearch(cfg)
			agent.Tools = buildTools()
			result, stepErr = agent.StepStream(turnCtx, history, onToken, saveResults)
		}
		if stepErr == nil && recorder.lastModel != nil {
			newTurns = append(newTurns, *recorder.lastModel)
		}
		said = result.FinalText()
	}
	e.mu.Lock()
	saves := turn.saves
	e.mu.Unlock()
	if stepErr != nil && len(newTurns) == 0 && len(saves) > 0 {
		// Never hide a change, even if the reply was cut short.
		newTurns = append(newTurns, luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "I stopped early, but this is already saved."}}})
	}
	if stepErr != nil && (len(newTurns) == 0 || turn.wake && !turn.acted) {
		return fail(stepErr)
	}
	if turn.wake {
		if turn.quiet != nil {
			said = ""
		} else if said == "" && stepErr == nil && !turn.acted {
			return fail(errors.New("the model returned nothing"))
		}
		if said == "" && !turn.acted {
			return ChatMessage{}, e.checked(sessionID, turn, started, "")
		}
		// Keep only the finished message, not what was written along the way.
		for i, m := range newTurns {
			if m.Role == luft.RoleAssistant && (i < len(newTurns)-1 || said == "") {
				newTurns[i].Content = slices.DeleteFunc(slices.Clone(m.Content), func(b luft.ContentBlock) bool { return b.Type == luft.TypeText })
			}
		}
		if err := e.checked(sessionID, turn, started, said); err != nil {
			return fail(err)
		}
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
	last.Native = session
	last.Surfaces = surfaces
	last.Saved = saves
	if stepErr == nil && turn.suggestion != nil && said != "" {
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
		Body:      said,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if turn.wake {
		if said == "" {
			// Something changed without a message. Point to it quietly.
			_ = e.changeChat(context.WithoutCancel(ctx), sessionID, func(c *chats.Chat) error { c.Unread = true; return nil })
		}
		return reply, nil
	}
	if stored.Follow != nil {
		_ = e.changeFollow(sessionID, seen)
	}
	if f := stored.Follow; f != nil && f.Next.IsZero() && !f.Paused && !turn.scheduled {
		// The user replied, so go on even if the model forgot to say when.
		_ = e.changeFollow(sessionID, func(f *chats.Follow) { f.Next = again(*f, time.Now()) })
	}
	e.publish(WireEvent{Type: "turn_done", SessionID: sessionID, Text: reply.Body})
	if reply.Body != "" && time.Since(started) >= longTurn && !e.present() {
		e.tell(sessionID, reply.Body)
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
func (e *Engine) beginTurn(ctx context.Context, turn *chatTurn, stored chats.Chat, req ChatRequest, msg luft.Message, tools luft.Toolset) (turnBase, error) {
	c, err := e.chat(ctx, stored.ID)
	if err != nil {
		return turnBase{}, err
	}
	base := turnBase{Chat: c, from: c.Head}
	if base.path, err = e.Chats.Messages(ctx, c.Head); err != nil {
		return base, err
	}
	parent := c.Head
	var details chats.Details
	details.RequestID = req.RequestID
	details.Sources = turn.sources
	if c.Folder != turn.folder || !slices.Equal(c.Notes, stored.Notes) || !slices.Equal(c.Allowed, stored.Allowed) {
		return base, errors.New("the chat context changed. Review it before sending")
	}
	if req.Work != nil && req.Model.Provider == "" && req.Work.Destination != e.resolved(c.Model.Apply(e.Settings.Get())) {
		return base, errors.New("the model changed. Review it before sending")
	}
	if req.Work != nil && !req.Work.Shared {
		review := len(base.path) > 0 || len(turn.sources) > 0
		for _, m := range slices.Backward(base.path) {
			if m.Model != nil {
				review = *m.Model != req.Work.Destination
				break
			}
		}
		if review {
			return base, errors.New("confirm sharing this conversation and its context with the selected model")
		}
	}
	switch {
	case req.wake != nil:
		// Nothing is saved unless there is something to say.
		base.path = append(base.path, chats.Message{Message: msg, At: time.Now()})
		return base, nil
	case req.Retry:
		// Nothing changes until there is a new reply.
		user := len(base.path) - 1
		for user >= 0 && !isUserTurn(base.path[user].Message) {
			user--
		}
		// A check Breeze started itself has no question to answer again.
		if user < 0 || isWake(base.path[user].Message) {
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
	if question.ID == "" {
		saved, err := e.Chats.Append(ctx, base.ID, base.from, base.from, append([]chats.Message{question}, replies...)...)
		if err != nil {
			return nil, err
		}
		return saved[1:], nil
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
	turn.cancel(nil)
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
	path, err := e.Chats.DisplayMessages(ctx, c.Head)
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
	if turn := e.turns[sessionID]; turn.busy() {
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
		if isWake(msg.Message) {
			receipt = -1
			out = append(out, ChatMessage{ID: msg.ID, Role: "wake", CreatedAt: at})
			continue
		}
		if msg.Role == luft.RoleUser {
			body, atts := splitUserMessage(msg.Message)
			if body != "" || len(atts) > 0 {
				row := ChatMessage{ID: msg.ID, Role: msg.Role, CreatedAt: at, Body: body, Attachments: atts, Sources: msg.Sources}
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
					} else if out[i].ToolName == saveTool || out[i].ToolName == oldSaveTool {
						status = "Saved · "
						_, _ = fmt.Sscanf(blk.Content, "Saved note %s", &out[i].Target)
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
				case saveTool, oldSaveTool:
					label = "Note"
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
				case "artifact_read", "artifact_write", "artifact_edit", "artifact_data_write":
					label = "Artifact"
					if blk.Name == "artifact_read" {
						label = "Read artifact"
					}
					var link struct{ Slug string }
					if json.Unmarshal(blk.Input, &link) == nil {
						target = artifacts.SanitizeSlug(link.Slug)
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
		if len(msg.Saved) > 0 && len(out) > 0 {
			row := &out[len(out)-1]
			for _, s := range msg.Saved {
				row.Saved = append(row.Saved, SavedChange{ID: s.ID, Kind: s.Kind, Action: s.Action, Target: s.Target, Title: s.Title, Undone: s.Undone})
			}
		}
	}
	return out
}

// openArtifact tells the model what the user is looking at.
func (e *Engine) openArtifact(slug string) string {
	if slug == "" {
		return ""
	}
	art, err := e.Artifacts.Get(slug)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("\nThe user last opened the artifact %q (slug: %s) in this chat. A request to change something without saying what is probably about it.\n", art.Title, art.Slug)
}

// RefreshArtifact asks Breeze to bring an artifact up to date, in the chat
// where it was last worked on. It returns that chat, or ErrBusy if the chat
// is answering.
func (e *Engine) RefreshArtifact(ctx context.Context, slug, customPrompt string) (string, error) {
	art, err := e.Artifacts.Get(slug)
	if err != nil {
		return "", err
	}
	session := MainSession
	if art.Chat == "" && art.Folder != "" {
		fresh, err := e.CreateInFolder(ctx, art.Folder, art.Title)
		if err != nil {
			return "", err
		}
		session = fresh.ID
	} else if art.Chat != "" {
		c, err := e.Chats.Get(ctx, art.Chat)
		if err != nil {
			return "", errLibrary
		}
		session = c.ID
		if !c.Archived.IsZero() {
			fresh, err := e.CreateInFolder(ctx, c.Folder, art.Title)
			if err != nil {
				return "", err
			}
			session = fresh.ID
		}
	}
	if e.SessionBusy(session) {
		return "", ErrBusy
	}
	instruction := strings.TrimSpace(customPrompt)
	if instruction == "" {
		instruction = art.RefreshPrompt
	}
	if instruction == "" {
		instruction = "Bring it up to date with what you know and any relevant live information."
	}
	prompt := fmt.Sprintf("Refresh the artifact “%s”. %s", art.Title, instruction)
	return session, e.StartChatRequest(ctx, ChatRequest{SessionID: session, Text: prompt, Artifact: art.Slug})
}
