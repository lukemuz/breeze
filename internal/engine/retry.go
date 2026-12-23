package engine

import (
	"errors"
	"strconv"
	"strings"

	"github.com/lukemuz/luft"
)

// PastReply is an answer the user replaced by retrying. It stays visible next
// to the current one and is never sent to a model.
type PastReply struct {
	Body  string       `json:"body"`
	Model *ModelChoice `json:"model,omitempty"`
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
	reads := map[string]bool{"web_fetch": true, "suggest_save": true, "skill_read": true}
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
}

// replaceReply makes room for a new answer after the user turn at index user,
// keeping the old answer's text.
func replaceReply(s *luft.Session, user, end int) {
	models, _ := luft.GetState[map[string]ModelChoice](s, "models")
	var old PastReply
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
