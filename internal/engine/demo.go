package engine

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/lukemuz/luft"
)

// The demo uses the same tools, receipts and undo controls as a live chat.
// Only the model's choices and replies are scripted.
type builtInMockProvider struct{}

func (m builtInMockProvider) Call(ctx context.Context, req luft.ProviderRequest) (luft.ProviderResponse, error) {
	return m.Stream(ctx, req, nil)
}

func (builtInMockProvider) Stream(ctx context.Context, req luft.ProviderRequest, onDelta func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	say := func(reply string) (luft.ProviderResponse, error) {
		if onDelta != nil {
			for _, word := range strings.SplitAfter(reply, " ") {
				if err := ctx.Err(); err != nil {
					return luft.ProviderResponse{}, err
				}
				onDelta(luft.ContentBlock{Type: luft.TypeText, Text: word})
			}
		}
		return luft.ProviderResponse{
			Content:    []luft.ContentBlock{{Type: luft.TypeText, Text: reply}},
			StopReason: "end_turn",
		}, nil
	}
	toolUse := func(id, name string, input any) (luft.ProviderResponse, error) {
		in, _ := json.Marshal(input)
		return luft.ProviderResponse{
			Content:    []luft.ContentBlock{{Type: luft.TypeToolUse, ID: id, Name: name, Input: in}},
			StopReason: "tool_use",
		}, nil
	}
	hasTool := func(name string) bool {
		for _, t := range req.Tools {
			if t.Name == name {
				return true
			}
		}
		return false
	}

	// Each example takes one action. Don't interpret attachments, older turns
	// or the output of a tool as another request.
	var text string
	if n := len(req.Messages); n > 0 {
		last := req.Messages[n-1]
		for _, block := range last.Content {
			if block.Type == luft.TypeToolResult {
				return say(demoResult(block))
			}
		}
		if isUserTurn(last) {
			text = strings.TrimSpace(last.Content[0].Text)
		}
	}

	if hasTool("stay_quiet") {
		if strings.HasSuffix(text, "\nContinue: "+demoReminder) && hasTool("follow_up") {
			return toolUse("call_demo_due", "follow_up", map[string]string{"next": "stop"})
		}
		return say("This is a scheduled demo check. No live sources were checked. Open the bar above this chat to pause or stop it.")
	}

	lower := strings.TrimRight(strings.ToLower(text), ".!?")
	lower = strings.ReplaceAll(lower, "’", "'")
	switch {
	case lower == "make a packing list for today's train trip" && hasTool(saveTool):
		due := " @" + time.Now().Format(time.DateOnly)
		return toolUse("call_demo_list", saveTool, map[string]string{
			"title": "Train trip packing list",
			"text":  "- [ ] Download train tickets" + due + "\n- [ ] Pack a phone charger" + due + "\n- [ ] Fill a water bottle" + due,
		})
	case lower == "remind me in 5 minutes to pack my phone charger" && hasTool("follow_up"):
		return toolUse("call_demo_reminder", "follow_up", map[string]any{"what": demoReminder, "next": "5m", "asked": true})
	case strings.HasPrefix(lower, "remember ") && hasTool("remember"):
		fact := strings.TrimSpace(text[len("remember "):])
		return toolUse("call_demo_mem", "remember", map[string]string{"text": oneLine(strings.TrimPrefix(fact, "that "), 200)})
	case (strings.Contains(lower, "what needs me") || strings.Contains(lower, "today") || strings.Contains(lower, "briefing")) && hasTool("briefing_read"):
		return toolUse("call_demo_briefing", "briefing_read", map[string]any{})
	case (strings.HasPrefix(lower, "keep an eye ") || strings.HasPrefix(lower, "watch ") || strings.HasPrefix(lower, "every day ")) && hasTool("follow_up"):
		return toolUse("call_demo_follow", "follow_up", map[string]any{"what": oneLine(text, 200), "next": "6h", "asked": true})
	}
	for _, w := range []string{"claude", "codex", "agy"} {
		if strings.HasPrefix(lower, "ask "+w+" ") && hasTool("delegate_"+w) {
			return toolUse("call_demo_worker", "delegate_"+w, map[string]string{"prompt": text})
		}
	}
	return say("The demo uses scripted replies. Try **Make a packing list for today's train trip** to get a checklist you can edit, or ask **What’s due today?**\n\nFor other questions, connect a model in **Settings → Model**.")
}

const demoReminder = "Pack my phone charger"

// Tool output can include private IDs, raw JSON and instructions meant only
// for a model. Leave the details to the corresponding live card in the chat.
func demoResult(b luft.ContentBlock) string {
	if b.IsError {
		return "I couldn’t finish that demo step. Try again in a new chat."
	}
	switch b.ToolUseID {
	case "call_demo_list":
		return "I saved your packing list. Check off an item here, then ask **What’s due today?** to see what’s left."
	case "call_demo_mem":
		switch b.Content {
		case "Already known.":
			return "That preference is already in **About me**."
		case "Saved.":
			return "I saved that in **About me**. Other chats can use it too. Choose **Undo** to remove it."
		default:
			return "Review the suggested change before adding it to **About me**."
		}
	case "call_demo_briefing":
		var report chatBriefingResult
		if json.Unmarshal([]byte(b.Content), &report) != nil {
			return "Open **Today** to see your tasks and updates."
		}
		if report.HiddenCount > 0 {
			return "Some items are private. Open **Today** to review them on this device."
		}
		if len(report.Items) == 0 {
			return "You’re caught up here. Tasks with a due date will appear in **Today**."
		}
		for _, item := range report.Items {
			if item.Kind == "task" {
				return "Check off a task here and the original list updates too."
			}
		}
		return "Here’s what’s changed in your chats."
	case "call_demo_reminder":
		return "I’ll remind you here in five minutes. Open the bar above this chat and choose **Check now** to try it right away, or **Stop** to cancel."
	case "call_demo_due":
		return "Time to pack your phone charger. That was a one-time reminder."
	case "call_demo_follow":
		return "I’ll run a demo check here every six hours. It won’t look up live information. Open the bar above this chat to check now, pause or stop."
	case "call_demo_worker":
		if strings.Contains(b.Content, "was not approved") {
			return "Okay, I didn’t run it."
		}
		return "I started a simulated job. Its report will appear in this chat."
	}
	return "That demo step is complete."
}
