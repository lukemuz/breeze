package engine

import (
	"errors"
	"slices"
	"strings"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/luft"
)

var (
	ErrRetry      = errors.New("nothing to retry in this chat")
	errRetryActed = errors.New("this reply already did something, such as saving a note. Send a follow-up instead of retrying")
	errEditActed  = errors.New("a later reply already did something, such as saving a note. Send a new message instead of editing this one")
	errEditGone   = errors.New("this message changed. Reload the chat and try again")
)

// jobReportMark starts every report that a background task adds to a chat.
// Older chats hold the same words, so keep them.
const jobReportMark = "[Background job report: "

// retryable refuses to replay a turn that changed something. Repeating it
// could create a second note or draft. Unknown tools count as changes.
func retryable(replaced []chats.Message, tools luft.Toolset) error {
	reads := map[string]bool{"web_fetch": true, "suggest_save": true, "skill_read": true, "remember": true, "follow_up": true, "stay_quiet": true}
	for _, b := range tools.Bindings {
		if b.Meta.ReadOnly {
			reads[b.Tool.Name] = true
		}
	}
	for _, m := range replaced {
		for _, b := range m.Content {
			if b.Type == luft.TypeToolUse && !reads[b.Name] || b.Type == luft.TypeText && strings.HasPrefix(b.Text, jobReportMark) {
				return errRetryActed
			}
		}
	}
	return nil
}

// editedTurn finds a user message and returns its index and new wording.
func editedTurn(path []chats.Message, id, text string, tools luft.Toolset) (int, luft.Message, error) {
	at := slices.IndexFunc(path, func(m chats.Message) bool { return m.ID == id })
	if at < 0 || !isUserTurn(path[at].Message) {
		return 0, luft.Message{}, errEditGone
	}
	if err := retryable(path[at+1:], tools); err != nil {
		return 0, luft.Message{}, errEditActed
	}
	edited := editedMessage(path[at].Message, text)
	if len(edited.Content) == 0 {
		return 0, luft.Message{}, errors.New("message cannot be empty")
	}
	return at, edited, nil
}

// editedMessage swaps the user's text and keeps their attachments.
func editedMessage(m luft.Message, text string) luft.Message {
	out := luft.Message{Role: m.Role}
	if text = strings.TrimSpace(text); text != "" {
		out.Content = append(out.Content, luft.ContentBlock{Type: luft.TypeText, Text: text})
	}
	for _, b := range m.Content {
		if b.Type != luft.TypeText || strings.HasPrefix(b.Text, attachmentMark) {
			out.Content = append(out.Content, b)
		}
	}
	return out
}
