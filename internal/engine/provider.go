package engine

import (
	"errors"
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
