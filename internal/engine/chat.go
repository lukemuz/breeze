package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lukemuz/luft"
)

// ErrBusy is returned when a chat turn is already running.
var ErrBusy = errors.New("Breeze is still working on the previous message")

// chatRecorder streams tool activity for chat turns.
type chatRecorder struct {
	engine    *Engine
	sessionID string
}

func (r *chatRecorder) Record(_ context.Context, ev luft.Event) {
	switch ev.Type {
	case luft.EventToolCallStart:
		r.engine.mu.Lock()
		r.engine.liveActivity = fmt.Sprintf("Running %s...", ev.ToolName)
		r.engine.mu.Unlock()
		r.engine.publish(WireEvent{Type: "tool_start", SessionID: r.sessionID, ToolName: ev.ToolName, Detail: string(ev.ToolInput)})
	case luft.EventToolCallEnd:
		r.engine.mu.Lock()
		r.engine.liveActivity = ""
		r.engine.mu.Unlock()
		r.engine.publish(WireEvent{Type: "tool_end", SessionID: r.sessionID, ToolName: ev.ToolName})
	}
}

// IsBusy reports whether a chat turn is running.
func (e *Engine) IsBusy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.chatBusy
}

// appendToSession appends a message to a stored session under sessionMu.
func (e *Engine) appendToSession(ctx context.Context, sessionID string, msg luft.Message) error {
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	sess, err := luft.Load(ctx, e.Sessions, sessionID)
	if err != nil {
		return err
	}
	sess.History = append(sess.History, msg)
	return luft.Save(ctx, e.Sessions, sess)
}

// SendMessage runs one streaming user turn in sessionID (default "main").
func (e *Engine) SendMessage(ctx context.Context, sessionID, text string) (ChatMessage, error) {
	if sessionID == "" {
		sessionID = MainSession
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ChatMessage{}, errors.New("message cannot be empty")
	}

	turnCtx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	if e.chatBusy {
		e.mu.Unlock()
		cancel()
		return ChatMessage{}, ErrBusy
	}
	e.chatBusy = true
	e.chatCancel = cancel
	e.liveDraft = ""
	e.liveActivity = "Thinking..."
	e.mu.Unlock()

	defer func() {
		cancel()
		e.mu.Lock()
		e.chatBusy = false
		e.chatCancel = nil
		e.liveDraft = ""
		e.liveActivity = ""
		e.mu.Unlock()
		e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})
	}()

	fail := func(err error) (ChatMessage, error) {
		msg := err.Error()
		if errors.Is(err, context.Canceled) {
			msg = "Stopped."
		}
		e.publish(WireEvent{Type: "turn_error", SessionID: sessionID, Text: msg})
		return ChatMessage{}, err
	}

	// Fail before saving anything so the user's text isn't silently consumed.
	client, _, err := e.buildClient(&chatRecorder{engine: e, sessionID: sessionID}, 8192)
	if err != nil {
		return fail(err)
	}

	e.sessionMu.Lock()
	sess, err := luft.Load(turnCtx, e.Sessions, sessionID)
	if err != nil {
		e.sessionMu.Unlock()
		return fail(err)
	}
	sess.History = append(sess.History, luft.NewUserMessage(text))
	if err := luft.Save(turnCtx, e.Sessions, sess); err != nil {
		e.sessionMu.Unlock()
		return fail(err)
	}
	baseLen := len(sess.History)
	history := append([]luft.Message(nil), sess.History...)
	e.sessionMu.Unlock()
	e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})

	trimmedLen := len(history)
	agent := luft.Agent{
		Client:  client,
		System:  e.chatPrompt(),
		Tools:   e.buildChatToolset(sessionID),
		Context: luft.ContextManager{MaxTokens: 24000, KeepRecent: 20},
		MaxIter: 10,
		Hooks: luft.Hooks{OnStep: func(_ context.Context, h []luft.Message) {
			trimmedLen = len(h)
		}},
	}

	onToken := func(b luft.ContentBlock) {
		if b.Type != luft.TypeText || b.Text == "" {
			return
		}
		e.mu.Lock()
		e.liveDraft += b.Text
		e.liveActivity = ""
		e.mu.Unlock()
		e.publish(WireEvent{Type: "token", SessionID: sessionID, Text: b.Text})
	}

	result, err := agent.StepStream(turnCtx, history, onToken, nil)
	if err != nil {
		return fail(err)
	}

	// The model saw a trimmed history; persist the full history plus only the
	// new turns, and keep anything appended meanwhile (e.g. job reports).
	var newTurns []luft.Message
	if trimmedLen <= len(result.Messages) {
		newTurns = result.Messages[trimmedLen:]
	}
	e.sessionMu.Lock()
	cur, err := luft.Load(context.Background(), e.Sessions, sessionID)
	if err == nil && len(cur.History) >= baseLen {
		extra := append([]luft.Message(nil), cur.History[baseLen:]...)
		merged := append(append(cur.History[:baseLen:baseLen], newTurns...), extra...)
		cur.History = merged
		err = luft.Save(context.Background(), e.Sessions, cur)
	}
	e.sessionMu.Unlock()
	if err != nil {
		return fail(err)
	}

	reply := ChatMessage{
		ID:        fmt.Sprintf("m-%d", baseLen+len(newTurns)),
		Role:      "assistant",
		Body:      result.FinalText(),
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	e.publish(WireEvent{Type: "turn_done", SessionID: sessionID, Text: reply.Body})
	return reply, nil
}

// CancelChat aborts any in-flight chat turn.
func (e *Engine) CancelChat() bool {
	e.mu.Lock()
	cancel := e.chatCancel
	e.mu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

// ClearSession archives and then empties the chat history for sessionID.
// The archived copy is kept as "archive-<timestamp>" in the session store.
func (e *Engine) ClearSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		sessionID = MainSession
	}
	e.CancelChat()
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	if cur, err := luft.Load(ctx, e.Sessions, sessionID); err == nil && len(cur.History) > 0 {
		archive := &luft.Session{ID: "archive-" + time.Now().UTC().Format("20060102-150405"), History: cur.History}
		if err := luft.Save(ctx, e.Sessions, archive); err != nil {
			return err
		}
	}
	if err := luft.Save(ctx, e.Sessions, &luft.Session{ID: sessionID}); err != nil {
		return err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: sessionID})
	return nil
}

// Messages returns flattened UI chat messages plus live streaming state.
func (e *Engine) Messages(ctx context.Context, sessionID string) ([]ChatMessage, bool, string, string) {
	if sessionID == "" {
		sessionID = MainSession
	}
	sess, err := luft.Load(ctx, e.Sessions, sessionID)
	out := make([]ChatMessage, 0)
	if err == nil {
		for idx, msg := range sess.History {
			if txt := strings.TrimSpace(luft.TextContent(msg)); txt != "" {
				out = append(out, ChatMessage{ID: fmt.Sprintf("msg-%d", idx+1), Role: string(msg.Role), Body: txt})
			}
			for bIdx, blk := range msg.Content {
				if blk.Type == luft.TypeToolUse {
					out = append(out, ChatMessage{
						ID:       fmt.Sprintf("tool-%d-%d", idx+1, bIdx+1),
						Role:     "activity",
						ToolName: blk.Name,
						Body:     "Used " + blk.Name,
					})
				}
			}
		}
	}
	e.mu.Lock()
	busy, draft, activity := e.chatBusy, e.liveDraft, e.liveActivity
	e.mu.Unlock()
	return out, busy, draft, activity
}

// RefreshArtifact asks Breeze to refresh an artifact using its refresh_prompt.
// It returns ErrBusy immediately if a chat turn is running.
func (e *Engine) RefreshArtifact(ctx context.Context, slug, customPrompt string) error {
	art, err := e.Artifacts.Get(slug)
	if err != nil {
		return err
	}
	if e.IsBusy() {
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
	go func() { _, _ = e.SendMessage(ctx, MainSession, prompt) }()
	return nil
}
