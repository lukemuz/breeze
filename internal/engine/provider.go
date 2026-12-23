package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/luft"
	"github.com/lukemuz/luft/providers/openai"
	"github.com/lukemuz/luft/providers/openrouter"
)

// ErrNoProvider explains how to configure a model when none is usable.
var ErrNoProvider = errors.New("no model configured: sign in to ChatGPT, choose a local model or add an OpenRouter key in Settings")

func (e *Engine) providerFor(s config.Settings, background bool) (luft.Provider, string, error) {
	e.mu.Lock()
	custom := e.customProvider
	e.mu.Unlock()

	var provider luft.Provider
	var model string
	var err error

	switch {
	case custom != nil:
		provider = custom
		model = "custom"
	case s.Provider == config.ProviderChatGPT:
		provider, model, err = e.ChatGPT.ProviderFor(s.ChatGPTModel, background)
		if err != nil {
			return nil, "", err
		}
	case s.Provider == config.ProviderLocal:
		apiKey := s.LocalAPIKey
		if apiKey == "" {
			apiKey = "local"
		}
		if strings.TrimSpace(s.LocalBaseURL) == "" {
			return nil, "", ErrNoProvider
		}
		provider, err = openai.NewProvider(openai.Config{
			HTTPClient: &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
			APIKey:     apiKey,
			BaseURL:    strings.TrimRight(s.LocalBaseURL, "/"),
		})
		if err != nil {
			return nil, "", err
		}
		model = s.LocalModel
		if model == "" {
			model = "qwen3:30b"
		}
	case s.Provider == config.ProviderMock:
		provider = builtInMockProvider{}
		model = "breeze-demo"
	case s.Provider == config.ProviderOpenRouter:
		key := s.EffectiveOpenRouterKey()
		if key == "" {
			return nil, "", ErrNoProvider
		}
		provider, err = openrouter.NewProvider(openrouter.Config{APIKey: key})
		if err != nil {
			return nil, "", err
		}
		model = s.OpenRouterModel
		if model == "" {
			model = "google/gemini-2.5-flash"
		}
	default:
		return nil, "", ErrNoProvider
	}

	return provider, model, nil
}

func (e *Engine) clientFor(s config.Settings, rec luft.Recorder, maxTokens int, background bool) (*luft.Client, string, error) {
	provider, model, err := e.providerFor(s, background)
	if err != nil {
		return nil, "", err
	}
	if maxTokens <= 0 {
		maxTokens = chatReply
	}
	client, err := luft.New(luft.Config{
		Provider:  provider,
		Model:     model,
		MaxTokens: maxTokens,
		Recorder:  rec,
	})
	return client, model, err
}

// builtInMockProvider gives a zero-key demo that exercises streaming, memory,
// approvals and goal runs without calling any real model.
type builtInMockProvider struct{}

func (m builtInMockProvider) Call(ctx context.Context, req luft.ProviderRequest) (luft.ProviderResponse, error) {
	return m.Stream(ctx, req, nil)
}

func (builtInMockProvider) Stream(ctx context.Context, req luft.ProviderRequest, onDelta func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	lastUser := ""
	var lastResult string
	hasToolResult := false
	for i := len(req.Messages) - 1; i >= 0; i-- {
		for _, b := range req.Messages[i].Content {
			if b.Type == luft.TypeToolResult && !hasToolResult {
				hasToolResult = true
				lastResult = b.Content
			}
		}
		if req.Messages[i].Role == luft.RoleUser {
			if t := luft.TextContent(req.Messages[i]); t != "" {
				lastUser = t
				break
			}
		}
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

	// Goal runs: file a demo report.
	if hasTool("goal_report") {
		if !hasToolResult {
			title := "this goal"
			for _, line := range strings.Split(lastUser, "\n") {
				if strings.HasPrefix(line, "Title: ") {
					title = strings.TrimPrefix(line, "Title: ")
				}
			}
			return toolUse("call_demo_report", "goal_report", map[string]string{
				"outcome": "progress",
				"summary": fmt.Sprintf("Demo run for %q. Breeze is in Demo mode, so nothing was actually checked. Pick a real model in Settings.", title),
			})
		}
		return luft.ProviderResponse{Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "Reported."}}, StopReason: "end_turn"}, nil
	}

	lower := strings.ToLower(lastUser)
	if !hasToolResult {
		// Delegate only to the worker the user named.
		for _, w := range []string{"claude", "codex", "agy"} {
			if strings.Contains(lower, w) && hasTool("delegate_"+w) {
				return toolUse("call_demo_worker", "delegate_"+w, map[string]string{"prompt": lastUser})
			}
		}
		if strings.Contains(lower, "what needs me") || strings.Contains(lower, "today") || strings.Contains(lower, "briefing") {
			if hasTool("briefing_read") {
				return toolUse("call_demo_briefing", "briefing_read", map[string]any{})
			}
		}
		if strings.Contains(lower, "goal") || strings.Contains(lower, "keep an eye") || strings.Contains(lower, "watch ") {
			if hasTool("goal_create") {
				return toolUse("call_demo_goal", "goal_create", map[string]any{
					"title":       demoTitle(lastUser),
					"objective":   lastUser,
					"check_every": "6h",
				})
			}
		}
		if strings.Contains(lower, "remember") {
			return toolUse("call_demo_mem", "remember", map[string]string{"text": demoFact(lastUser)})
		}
	}

	reply := fmt.Sprintf("Demo mode reply to: **%s**\n\n- Pick **ChatGPT**, a **local model**, or **OpenRouter** in Settings when you're ready.\n- Try `what needs me today?`, `remember I prefer direct trains`, `watch the Tauri changelog for v3` (creates a goal), or `ask claude to summarize this repo` (approval card).", lastUser)
	if hasToolResult {
		switch {
		case strings.Contains(lastResult, "was not approved"):
			reply = "Okay, I didn't run it."
		case strings.HasPrefix(strings.ToLower(lastResult), "error"):
			reply = "That didn't work: " + lastResult
		default:
			reply = "Done. " + lastResult
		}
	}
	if onDelta != nil {
		for _, word := range strings.SplitAfter(reply, " ") {
			select {
			case <-ctx.Done():
				return luft.ProviderResponse{}, ctx.Err()
			default:
			}
			onDelta(luft.ContentBlock{Type: luft.TypeText, Text: word})
		}
	}
	return luft.ProviderResponse{
		Content:    []luft.ContentBlock{{Type: luft.TypeText, Text: reply}},
		StopReason: "end_turn",
	}, nil
}

// demoTitle makes a short goal title from a request in demo mode.
func demoTitle(text string) string {
	t := strings.TrimSpace(text)
	for _, p := range []string{"please ", "can you ", "keep an eye on ", "watch ", "track "} {
		if strings.HasPrefix(strings.ToLower(t), p) {
			t = strings.TrimSpace(t[len(p):])
		}
	}
	words := strings.Fields(t)
	if len(words) > 6 {
		words = words[:6]
	}
	if len(words) == 0 {
		return "Demo goal"
	}
	out := strings.Join(words, " ")
	return strings.ToUpper(out[:1]) + out[1:]
}

// demoFact keeps the part after "remember", as a real model would.
func demoFact(text string) string {
	if i := strings.Index(strings.ToLower(text), "remember"); i >= 0 {
		text = strings.TrimSpace(text[i+len("remember"):])
		text = strings.TrimPrefix(text, "that ")
	}
	return oneLine(text, 200)
}
