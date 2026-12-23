package engine

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/luft"
)

// PastReply is an answer the user replaced by retrying. It stays visible next
// to the current one and is never sent to a model.
type PastReply struct {
	// Prompt is the earlier wording when the user edited their message.
	Prompt string       `json:"prompt,omitempty"`
	Body   string       `json:"body"`
	Model  *ModelChoice `json:"model,omitempty"`
}

var ErrRetry = errors.New("nothing to retry in this chat")
var errRetryActed = errors.New("this reply already did something, such as saving a note or starting a goal. Send a follow-up instead of retrying")

const maxPastReplies = 8

// jobReportMark starts every worker report added to a chat.
const jobReportMark = "[Background job report: "

func messageID(index int) string { return "msg-" + strconv.Itoa(index+1) }

// retryable refuses to replay a turn that changed something. Repeating it
// could create a second goal, note or draft. Unknown tools count as changes.
func retryable(removed []luft.Message, tools luft.Toolset) error {
	reads := map[string]bool{"web_fetch": true, "suggest_save": true, "skill_read": true, "remember": true}
	for _, b := range tools.Bindings {
		if b.Meta.ReadOnly {
			reads[b.Tool.Name] = true
		}
	}
	for _, m := range removed {
		for _, b := range m.Content {
			if b.Type == luft.TypeToolUse && !reads[b.Name] || b.Type == luft.TypeText && strings.HasPrefix(b.Text, jobReportMark) {
				return errRetryActed
			}
		}
	}
	return nil
}

// dropReply removes History[from:to] and everything recorded about it.
func dropReply(s *luft.Session, from, to int) {
	times, _ := luft.GetState[[]string](s, "message_times")
	if len(times) > from {
		times = append(times[:from:from], times[min(to, len(times)):]...)
		_ = luft.SetState(s, "message_times", times)
	}
	s.History = append(s.History[:from:from], s.History[to:]...)
	stale := func(id string) bool {
		n, err := strconv.Atoi(strings.TrimPrefix(id, "msg-"))
		return err == nil && n > from
	}
	if offers, _ := luft.GetState[map[string]Suggestion](s, "suggestions"); len(offers) > 0 {
		for id := range offers {
			if stale(id) {
				delete(offers, id)
			}
		}
		_ = luft.SetState(s, "suggestions", offers)
	}
	if models, _ := luft.GetState[map[string]ModelChoice](s, "models"); len(models) > 0 {
		for id := range models {
			if stale(id) {
				delete(models, id)
			}
		}
		_ = luft.SetState(s, "models", models)
	}
	if past, _ := luft.GetState[map[string][]PastReply](s, "past_replies"); len(past) > 0 {
		maps.DeleteFunc(past, func(id string, _ []PastReply) bool { return stale(id) })
		_ = luft.SetState(s, "past_replies", past)
	}
	if saved, _ := luft.GetState[map[string][]memory.Change](s, "remembered"); len(saved) > 0 {
		maps.DeleteFunc(saved, func(id string, _ []memory.Change) bool { return stale(id) })
		_ = luft.SetState(s, "remembered", saved)
	}
	if short, _ := luft.GetState[condensed](s, "condensed"); short.Through > from {
		_ = luft.SetState(s, "condensed", condensed{})
	}
}

// replaceReply makes room for a new answer after the user turn at index user,
// keeping the old answer's text.
func replaceReply(s *luft.Session, user, end int, prompt string) {
	models, _ := luft.GetState[map[string]ModelChoice](s, "models")
	old := PastReply{Prompt: prompt}
	for i := end - 1; i > user && old.Body == ""; i-- {
		if s.History[i].Role == luft.RoleAssistant {
			old.Body = strings.TrimSpace(luft.TextContent(s.History[i]))
			if m, ok := models[messageID(i)]; ok {
				old.Model = &m
			}
		}
	}
	if old.Body != "" {
		past, _ := luft.GetState[map[string][]PastReply](s, "past_replies")
		if past == nil {
			past = map[string][]PastReply{}
		}
		list := append(past[messageID(user)], old)
		past[messageID(user)] = list[max(0, len(list)-maxPastReplies):]
		_ = luft.SetState(s, "past_replies", past)
	}
	dropReply(s, user+1, end)
}

var (
	errEditActed = errors.New("a later reply already did something, such as saving a note or starting a goal. Send a new message instead of editing this one")
	errEditGone  = errors.New("this message changed. Reload the chat and try again")
)

// editTurn rewrites one user message and drops everything after it, so the
// chat continues from there. Later turns are kept in History, and an edit of
// the latest message keeps its old wording and answer beside the new one.
// It returns the index of the edited message.
func (e *Engine) editTurn(ctx context.Context, s *luft.Session, id, text string, tools luft.Toolset) (int, error) {
	at := slices.IndexFunc(s.History, func(m luft.Message) bool { return isUserTurn(m) })
	for ; at >= 0 && at < len(s.History) && (messageID(at) != id || !isUserTurn(s.History[at])); at++ {
	}
	if at < 0 || at >= len(s.History) {
		return 0, errEditGone
	}
	if err := retryable(s.History[at+1:], tools); err != nil {
		return 0, errEditActed
	}
	edited, before := editedMessage(s.History[at], text)
	if len(edited.Content) == 0 {
		return 0, errors.New("message cannot be empty")
	}
	if at == lastUserTurn(s.History) {
		replaceReply(s, at, len(s.History), before)
	} else {
		if err := e.keepCopy(ctx, s); err != nil {
			return 0, err
		}
		dropReply(s, at+1, len(s.History))
		// Earlier answers were to the old wording and are in the copy.
		if past, _ := luft.GetState[map[string][]PastReply](s, "past_replies"); past[id] != nil {
			delete(past, id)
			_ = luft.SetState(s, "past_replies", past)
		}
	}
	// The condensed text must not describe the old wording.
	if short, _ := luft.GetState[condensed](s, "condensed"); short.Through > at {
		_ = luft.SetState(s, "condensed", condensed{})
	}
	// An automatic title follows the first message. A chosen one stays.
	if first := slices.IndexFunc(s.History, func(m luft.Message) bool { return isUserTurn(m) }); first == at {
		if title, _ := luft.GetState[string](s, "title"); title == threadTitleFromMessage(s.History[at]) {
			_ = luft.SetState(s, "title", "")
		}
	}
	s.History[at] = edited
	return at, nil
}

// editedMessage swaps the user's text and keeps their attachments.
func editedMessage(m luft.Message, text string) (out luft.Message, before string) {
	out = luft.Message{Role: m.Role}
	if text = strings.TrimSpace(text); text != "" {
		out.Content = append(out.Content, luft.ContentBlock{Type: luft.TypeText, Text: text})
	}
	var old []string
	for _, b := range m.Content {
		if b.Type == luft.TypeText && !strings.HasPrefix(b.Text, attachmentMark) {
			old = append(old, strings.TrimSpace(b.Text))
			continue
		}
		out.Content = append(out.Content, b)
	}
	return out, strings.Join(old, "\n\n")
}
