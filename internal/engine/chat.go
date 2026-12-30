package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/lukemuz/breeze/internal/agents"
	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/luft"
)

// ErrBusy is returned when a chat turn is already running.
var ErrBusy = errors.New("Breeze is still working on the previous message")

type chatTurn struct {
	// opened are the folders an installed agent holds open.
	opened []linkedFolder
	target string
	// folder is where the chat is kept. place is the linked folder it works
	// in, which can change during the turn. moves counts how often it did.
	folder, place           string
	moves                   int
	revisionMu              sync.Mutex
	revisions               map[string]string
	sources                 map[string]string
	suggestion              *Suggestion
	cancel                  context.CancelCauseFunc
	done                    chan struct{}
	draft, activity, output string
	// live are the steps finished so far, shown until the turn is saved.
	live []ChatMessage
	// gap is set when what is written next starts a new passage.
	gap bool
	// A retry hides everything between these messages until it finishes. The
	// reply between them returns if it fails.
	hideAfter, hideThrough string
	// outside is set once this turn has read text other people wrote.
	outside     bool
	remembered  []memory.Change
	saves       []chats.Saved
	checkpoints []turnCheckpoint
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
	// stopped is set when the user ends the turn.
	stopped bool
	// more tells an installed agent about a message sent while it works, or
	// a change to when it asks.
	more chan struct{}
}

// quietTool hides bookkeeping that has its own display or none. skill_read
// is only in older chats.
func quietTool(name string) bool {
	return name == "skill_read" || name == "remember" || name == "follow_up" || name == "stay_quiet"
}

// activityFor says what a tool is doing in words a person would use.
func activityFor(tool string, input json.RawMessage) string {
	if doing, _ := step(tool, input); doing != "" {
		return doing
	}
	switch {
	case quietTool(tool):
		return "Thinking…"
	case tool == "web_search":
		return "Searching the web…"
	case tool == "web_fetch":
		return "Reading a web page…"
	case tool == "conversation_search":
		return "Searching past chats…"
	case tool == showTool:
		return "Opening it…"
	case tool == "artifact_write" || tool == "artifact_edit":
		return "Making the page…"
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
	// inputs holds what running tools were given, because luft reports it only
	// when they start.
	inputs map[string]json.RawMessage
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
		text := activityFor(ev.ToolName, ev.ToolInput)
		r.turn.activity = text
		if r.inputs == nil {
			r.inputs = map[string]json.RawMessage{}
		}
		r.inputs[ev.ToolUseID] = ev.ToolInput
		r.engine.mu.Unlock()
		if r.turn.wake {
			return
		}
		r.engine.publish(WireEvent{Type: "tool_start", SessionID: r.sessionID, ToolName: ev.ToolName, Text: text, Detail: string(ev.ToolInput)})
	case luft.EventToolCallEnd:
		r.engine.mu.Lock()
		r.turn.activity = ""
		r.turn.gap = true
		if _, done := step(ev.ToolName, r.inputs[ev.ToolUseID]); done != "" {
			r.turn.finished(ev.ToolUseID, ev.ToolName, done, ev.IsError)
		}
		delete(r.inputs, ev.ToolUseID)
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

// LiveOutput returns the latest streamed command output for a busy chat.
func (e *Engine) LiveOutput(id string) string {
	if id == "" {
		id = MainSession
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if t := e.turns[id]; t.busy() {
		return t.output
	}
	return ""
}

func (e *Engine) streamOutput(session, tool, tail string) {
	e.mu.Lock()
	turn := e.turns[session]
	wake := turn != nil && turn.wake
	if turn != nil {
		turn.touched = time.Now()
		turn.output = tail
	}
	e.mu.Unlock()
	if !wake {
		e.publish(WireEvent{Type: "tool_output", SessionID: session, ToolName: tool, Text: tail})
	}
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

// finished adds a completed step to the live transcript. The caller holds the
// engine's lock.
func (t *chatTurn) finished(id, tool, done string, failed bool) {
	if failed {
		done = "Declined or failed · " + done
	}
	t.live = append(t.live, ChatMessage{ID: "live-" + id, Role: "activity", ToolName: tool, Body: done, ToolError: failed})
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
	} else if len(req.waited) > 0 {
		userMsg = joined(req.waited)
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
	turn := &chatTurn{folder: stored.Folder, place: e.placeOf(stored), sources: map[string]string{}, revisions: map[string]string{}, cancel: cancel, done: make(chan struct{}), activity: "Thinking…", outside: len(req.Attachments) > 0 || req.task, tools: ids, wake: req.wake != nil, touched: started, more: make(chan struct{}, 1)}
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
		stopped := turn.stopped
		e.mu.Unlock()
		close(turn.done)
		e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})
		// After a stop or a problem the user decides what to do with the rest.
		if !stopped && (turnErr == nil || turn.wake) {
			e.answerQueued(sessionID)
		}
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
				return fail(errors.New("the selected note is unavailable. Review this check before resuming"))
			}
			req.Work = &Work{Note: n.ID, Revision: n.Revision, Folder: f.Folder, Destination: f.Model}
		}
		if f.Folder != stored.Folder || !slices.Equal(f.Notes, stored.Notes) || !slices.Equal(services(f.Allowed), services(stored.Allowed)) || e.resolved(cfg) != f.Model {
			_ = e.changeFollow(sessionID, func(f *chats.Follow) { f.Paused = true })
			return fail(errors.New("the original model or permissions changed. Review this check before resuming"))
		}
		want := f.Place
		if want == "" && f.Folder != "" {
			if _, err := e.FolderPath(f.Folder, true); err == nil {
				want = f.Folder
			}
		}
		if want != turn.place {
			// It goes on where it started, wherever the chat is now.
			if want != "" {
				_, allowed := stored.Places[want]
				if _, err := e.FolderPath(want, true); err != nil || !allowed && want != stored.Folder {
					_ = e.changeFollow(sessionID, func(f *chats.Follow) { f.Paused = true })
					return fail(errors.New("this check can no longer work in its folder. Review it before resuming"))
				}
			}
			e.mu.Lock()
			turn.place = want
			e.mu.Unlock()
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
	var native *agentTurn
	if cfg.Provider.IsCLI() {
		var a agents.Agent
		if a, err = e.agentFor(cfg.Provider); err == nil {
			native = &agentTurn{agent: a, model: e.resolved(cfg), effort: stored.Effort.For(e.resolved(cfg))}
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
	// The instructions and tools are the same in every chat with a model, so
	// that a model server reads them once. What belongs to this chat goes with
	// its first message, and what changes between messages with the newest.
	system := e.chatPromptFor(cfg) + libraryPrompt + followPrompt
	now := followContext(stored.Follow)
	if native == nil {
		system += taskPrompt + herePrompt
		now = focus + now
	} else if stored.Task == nil {
		system += taskPrompt
	}
	// setting describes where the chat works and opens that to an agent. It
	// is needed again if the chat moves during the turn.
	setting := func() (here string) {
		if native == nil {
			here = e.filesPrompt(sessionID)
			if stored.Task != nil {
				here += "\nThis chat is a background task itself, so start_task does not work here.\n"
			}
		} else {
			second := req.Retry && req.Model.Provider != ""
			native.folder, native.write = e.agentFolders(sessionID)
			native.write = native.write && !second
			e.mu.Lock()
			turn.opened = native.folder
			e.mu.Unlock()
			here = e.agentPrompt(sessionID, native.agent.Kind, native.folder, native.write, second) + focus
		}
		if stored.Folder != "" {
			here += fmt.Sprintf("\nThis conversation belongs to folder %q. Keep its decisions here and cite the relevant note titles. Never put folder details in global memory.\n", e.Projects.DisplayPath(stored.Folder))
		}
		return here
	}
	here := setting()
	// Finding, changing and testing something takes many small steps. A check
	// without a folder needs few.
	iterations := func() int {
		if turn.wake && e.place(sessionID) == "" {
			return 20
		}
		return 150
	}
	buildTools := func() luft.Toolset {
		ts := e.buildChatToolset(sessionID, cfg, selected...)
		if req.Retry && req.Model.Provider != "" {
			ts.Bindings = slices.DeleteFunc(ts.Bindings, func(b luft.ToolBinding) bool { return !b.Meta.ReadOnly })
		}
		if turn.wake {
			ts = e.wakeTools(ts, turn)
		}
		if native != nil {
			ts = agentTools(ts, native.agent.Kind, native.write)
		}
		return ts
	}
	if turn.wake {
		now += wakePrompt
	}
	tools := buildTools()

	limit, images := e.chatLimit(turnCtx, cfg)
	if !images && req.Work != nil && slices.ContainsFunc(userMsg.Content, func(b luft.ContentBlock) bool { return b.Type == luft.TypeImage }) {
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
	room := limit * 4 / 3
	background, err := e.liveNotes(turn, attached, room)
	if err != nil {
		return fail(err)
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
	now += undoneNotice(base.path) + e.openArtifact(req.Artifact) + e.placeNotice(turn, stored.Moved, base.path)
	prior := condensedIn(base.path, base.Condensed)
	e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})

	here += background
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
	if native == nil {
		history, err = luft.ContextManager{MaxTokens: limit, KeepRecent: 20, TokenCounter: countTokens}.Trim(turnCtx, plainSteps(history, tools))
		if err != nil {
			return fail(err)
		}
		history = withContext(history, here, now)
		limit += (len(here) + len(now)) / 4
	}

	agent := luft.Agent{
		Client: client,
		System: system,
		Tools:  tools,
		// One step at a time, so that a message can join between them.
		MaxIter: 1,
	}

	position := 0
	onToken := func(b luft.ContentBlock) {
		if b.Type == luft.TypeToolUse && b.Name != "" {
			// Writing a whole artifact takes a while before it is saved.
			if text := activityFor(b.Name, nil); text != "Working…" {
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
		if turn.gap && turn.draft != "" {
			b.Text = "\n\n" + b.Text
		}
		turn.gap = false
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
	model := e.resolved(cfg)
	// deliver saves what was said so far and adds the messages sent meanwhile.
	deliver := func(waiting []chats.Queued, take func() ([]luft.Message, map[string]string)) error {
		next, err := e.deliver(turnCtx, turn, base, func() []chats.Message {
			said, surfaces := take()
			return segment(said, model, surfaces)
		}, shortened, waiting)
		if err == nil {
			base, shortened, position = next, condensed{}, 0
		}
		return err
	}
	var said string
	var stepErr error
	var session *chats.NativeSession
	if native != nil {
		native.context, native.now, native.tools = system+here, now, tools
		log := &agentLog{surfaces: surfaces}
		for {
			session, stepErr = e.runAgent(turnCtx, turn, base, req, history, *native, log, onToken, func(waiting []chats.Queued) error { return deliver(waiting, log.take) })
			if !errors.Is(stepErr, errMoved) {
				break
			}
			// It opens a folder only when it starts, so it starts again there
			// and goes on from what it did so far. The user sees one reply.
			here = setting()
			native.tools = buildTools()
			if background, stepErr = e.liveNotes(turn, attached, room); stepErr != nil {
				break
			}
			history = history[:0:0]
			for _, m := range base.path {
				history = append(history, m.Message)
			}
			if !images {
				history = withoutImages(history)
			}
			history = prior.view(history)
			native.context = system + here + background
			native.done = log.sofar()
			native.moved = true
		}
		newTurns, said = log.end()
		surfaces = log.surfaces
		if stepErr == nil && len(newTurns) == 0 && turn.quiet == nil {
			stepErr = errors.New("the agent returned nothing")
		}
	} else {
		for step := 1; ; step++ {
			var result luft.LoopResult
			result, stepErr = agent.StepStream(turnCtx, history, onToken, saveResults)
			if stepErr != nil && step == 1 && len(newTurns) == 0 && len(tools.ProviderTools) > 0 && searchProblem(stepErr) {
				// Answer with Breeze's own search instead.
				e.refuseSearch(cfg)
				agent.Tools = buildTools()
				result, stepErr = agent.StepStream(turnCtx, history, onToken, saveResults)
			}
			unfinished := errors.Is(stepErr, luft.ErrMaxIter)
			if stepErr != nil && (!unfinished || step >= iterations()) {
				break
			}
			stepErr = nil
			if !unfinished && recorder.lastModel != nil {
				newTurns = append(newTurns, *recorder.lastModel)
				recorder.lastModel = nil
			}
			history, said = result.Messages, result.FinalText()
			waiting := e.waiting(turnCtx, turn, sessionID)
			if len(waiting) > 0 {
				stepErr = deliver(waiting, func() ([]luft.Message, map[string]string) {
					said, links := newTurns, surfaces
					newTurns, surfaces = nil, map[string]string{}
					return said, links
				})
				if stepErr == nil {
					msg := joined(waiting)
					if !images {
						msg = withoutImages([]luft.Message{msg})[0]
					}
					history = append(history, msg)
				} else if !errors.Is(stepErr, chats.ErrQueued) {
					break
				} else {
					waiting, stepErr = nil, nil // The user took it back just now.
				}
			}
			if !unfinished && len(waiting) == 0 {
				break
			}
			history = withinLimit(history, limit)
		}
	}
	e.finishCheckpoints(context.WithoutCancel(turnCtx), turn, sessionID)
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

	replies := segment(newTurns, model, surfaces)
	last := &replies[len(replies)-1]
	last.Native, last.Saved = session, saves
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
	if c.Folder != turn.folder || c.Place != stored.Place || !slices.Equal(c.Notes, stored.Notes) || !slices.Equal(c.Allowed, stored.Allowed) {
		return base, errors.New("the chat context changed. Review it before sending")
	}
	if req.Work != nil && req.Model.Provider == "" && req.Work.Destination != e.resolved(c.Model.Apply(e.Settings.Get())) {
		return base, errors.New("the model changed. Review it before sending")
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
	added, err := e.Chats.Append(ctx, c.ID, parent, c.Head, chats.Message{Message: msg, Details: details, Waited: queuedIDs(req.waited)})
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
	e.mu.Lock()
	turn.stopped = true
	e.mu.Unlock()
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
		for _, row := range turn.live {
			if !slices.ContainsFunc(out, func(m ChatMessage) bool { return m.ID == row.ID }) {
				out = append(out, row)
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
				row.Body, row.Brief = strings.CutPrefix(body, taskMark)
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
			if e.offered(msg.Suggestion) {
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
					} else if id := startedTask(out[i].ToolName, blk.Content); id != "" {
						status, out[i].Target = "Started · ", id
					}
					if _, done := step(out[i].ToolName, nil); done != "" && !blk.IsError {
						status = "" // It already reads as finished.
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
				if _, done := step(blk.Name, blk.Input); done != "" {
					label = done
				}
				switch blk.Name {
				case taskTool:
					var task struct{ Title string }
					_ = json.Unmarshal(blk.Input, &task)
					label = cmp.Or(oneLine(task.Title, 64), "Background task")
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
				case showTool:
					label = "Open on screen"
					target = shownArtifact(blk.Input)
				case "artifact_read", "artifact_write", "artifact_edit", "artifact_data_write", "artifact_pin":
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
					ToolName: blk.Name, Target: target, Detail: hasDetail(blk.Name),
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
