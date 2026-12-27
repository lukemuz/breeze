package engine

import (
	"cmp"
	"context"
	"errors"
	"log"
	"time"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/luft"
)

// A message can be sent while Breeze works. The model reads it after the step
// it is on, or right after its reply if it cannot be told sooner. Stopping
// leaves unread messages with the user.

// nudge tells an installed agent that something changed while it works.
func (t *chatTurn) nudge() {
	select {
	case t.more <- struct{}{}:
	default:
	}
}

// queue keeps a message for the reply that is being written.
func (e *Engine) queue(ctx context.Context, req ChatRequest) error {
	msg, err := buildUserMessage(ctx, req.Text, req.Attachments)
	if err != nil {
		return err
	}
	session := req.SessionID
	if session == "" {
		session = MainSession
	}
	c, err := e.chat(ctx, session)
	if err != nil {
		return err
	}
	if msg.Content, err = e.lookingAt(ctx, c, req.Work, msg.Content); err != nil {
		return err
	}
	if err := e.Chats.Queue(ctx, session, req.RequestID, chats.QueuedMessage{Message: msg, Tools: req.Tools, Artifact: req.Artifact}); err != nil {
		return err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: session})
	e.mu.Lock()
	turn := e.turns[session]
	if turn != nil {
		turn.nudge()
	}
	e.mu.Unlock()
	if turn == nil {
		e.answerQueued(session) // The reply ended just now.
	}
	return nil
}

// Send starts a reply, or leaves the message for the one being written.
func (e *Engine) Send(ctx context.Context, req ChatRequest) (queued bool, err error) {
	waiting, err := e.Chats.Waiting(ctx, cmp.Or(req.SessionID, MainSession))
	if err != nil {
		return false, err
	}
	// Messages left from a reply that stopped go first.
	if !e.SessionBusy(req.SessionID) && len(waiting) == 0 {
		if err := e.StartChatRequest(context.Background(), req); !errors.Is(err, ErrBusy) {
			return false, err
		}
	}
	if req.RequestID == "" {
		return false, ErrBusy
	}
	return true, e.queue(ctx, req)
}

// lookingAt adds the file or note beside the chat to a message about it.
func (e *Engine) lookingAt(ctx context.Context, c chats.Chat, w *Work, content []luft.ContentBlock) ([]luft.ContentBlock, error) {
	if w == nil || w.File == "" && w.Note == "" {
		return content, nil
	}
	if w.Folder != c.Folder {
		return nil, errors.New("the folder changed on another device. Check it before sending")
	}
	name, text := "", ""
	if w.File != "" {
		look := e.Preview
		if w.Diff {
			look = func(folder, path string) (Preview, error) { return e.Changes(ctx, folder, path) }
		}
		p, err := look(c.Folder, w.File)
		if err != nil {
			return nil, err
		}
		name, text = "File: "+cleanAttachmentName(w.File), "The user has "+w.File+" open.\n"+p.Text
		if w.Diff {
			text += "\n\nChanges relative to HEAD:\n" + p.Diff
		}
	} else {
		n, err := e.attachable(w.Note)
		if err != nil || n.Project != c.Folder || !n.InChat() {
			return nil, errLibrary
		}
		name, text = "Note: "+cleanAttachmentName(n.Title), "The user has this note open. Its ID is "+n.ID+". Read it before changing it."
	}
	return append(content, luft.ContentBlock{Type: luft.TypeText, Text: attachmentMark + name + attachmentClose + text}), nil
}

// Waiting lists the messages no model has read yet.
func (e *Engine) Waiting(ctx context.Context, session string) []ChatMessage {
	list, _ := e.Chats.Waiting(ctx, session)
	out := []ChatMessage{}
	for _, q := range list {
		body, files := splitUserMessage(q.Message)
		for i := range files {
			files[i].ImageBlock = nil // Pictures load once the message is in the chat.
		}
		out = append(out, ChatMessage{ID: q.ID, Role: luft.RoleUser, Body: body, Attachments: files, CreatedAt: q.At.Format(time.RFC3339Nano)})
	}
	return out
}

// TakeBack removes a message no model has read.
func (e *Engine) TakeBack(ctx context.Context, session, id string) error {
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	if err := e.Chats.TakeBack(ctx, session, id); err != nil {
		return err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: session})
	return nil
}

// AnswerQueued sends what was left waiting after a reply stopped.
func (e *Engine) AnswerQueued(ctx context.Context, session string) error {
	waiting, err := e.Chats.Waiting(ctx, session)
	if err != nil || len(waiting) == 0 {
		return err
	}
	return e.StartChatRequest(context.Background(), queuedRequest(session, waiting))
}

// answerQueued starts a reply to messages the last one did not reach.
func (e *Engine) answerQueued(session string) {
	ctx := e.context()
	if ctx.Err() != nil {
		return
	}
	waiting, err := e.Chats.Waiting(ctx, session)
	if err != nil || len(waiting) == 0 {
		return
	}
	e.following.Go(func() {
		if _, err := e.sendMessage(ctx, queuedRequest(session, waiting), nil); err != nil && !errors.Is(err, ErrBusy) && !errors.Is(err, chats.ErrQueued) {
			log.Printf("breezed: could not answer a waiting message: %v", err)
		}
	})
}

func queuedRequest(session string, waiting []chats.Queued) ChatRequest {
	last := waiting[len(waiting)-1]
	return ChatRequest{SessionID: session, waited: waiting, Tools: last.Tools, Artifact: last.Artifact}
}

// waiting lists what the user sent during this turn. A check Breeze started
// itself leaves it for a reply of its own.
func (e *Engine) waiting(ctx context.Context, turn *chatTurn, session string) []chats.Queued {
	if turn.wake {
		return nil
	}
	list, err := e.Chats.Waiting(ctx, session)
	if err != nil {
		return nil
	}
	return list
}

// joined makes one message of several.
func joined(waiting []chats.Queued) luft.Message {
	msg := luft.Message{Role: luft.RoleUser}
	for _, q := range waiting {
		msg.Content = append(msg.Content, q.Content...)
	}
	return msg
}

func queuedIDs(waiting []chats.Queued) []string {
	var ids []string
	for _, q := range waiting {
		ids = append(ids, q.ID)
	}
	return ids
}

// segment is what was said since the last message from the user.
func segment(msgs []luft.Message, model ModelChoice, surfaces map[string]string) []chats.Message {
	out := make([]chats.Message, len(msgs))
	for i, m := range msgs {
		out[i].Message = m
		if m.Role == luft.RoleAssistant {
			out[i].Model = &model
		}
	}
	if len(out) > 0 {
		out[len(out)-1].Surfaces = surfaces
	}
	return out
}

// deliver saves the reply so far, followed by the messages that were waiting.
// The turn goes on from there.
func (e *Engine) deliver(ctx context.Context, turn *chatTurn, base turnBase, take func() []chats.Message, short condensed, waiting []chats.Queued) (turnBase, error) {
	ctx = context.WithoutCancel(ctx)
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	now, err := e.Chats.Waiting(ctx, base.ID)
	if err != nil {
		return base, err
	}
	have := map[string]bool{}
	for _, q := range now {
		have[q.ID] = true
	}
	for _, q := range waiting {
		if !have[q.ID] {
			return base, chats.ErrQueued
		}
	}
	replies := take()
	e.mu.Lock()
	saves, remembered, shown := turn.saves, turn.remembered, len(turn.live)
	turn.saves, turn.remembered = nil, nil
	e.mu.Unlock()
	if len(replies) > 0 {
		replies[len(replies)-1].Saved = saves
	} else if len(saves) > 0 {
		replies = []chats.Message{{Message: luft.Message{Role: luft.RoleAssistant}, Details: chats.Details{Saved: saves}}}
	}
	question := chats.Message{Message: joined(waiting), At: time.Now(), Waited: queuedIDs(waiting)}
	saved, err := e.finishTurn(ctx, base, append(replies, question), short, remembered)
	if err != nil {
		return base, err
	}
	base.path = append(base.path[:len(base.path):len(base.path)], saved...)
	base.from = saved[len(saved)-1].ID
	e.mu.Lock()
	turn.live, turn.draft, turn.gap = turn.live[shown:], "", false
	turn.hideAfter, turn.hideThrough = "", ""
	e.mu.Unlock()
	e.publish(WireEvent{Type: "delivered", SessionID: base.ID})
	return base, nil
}
