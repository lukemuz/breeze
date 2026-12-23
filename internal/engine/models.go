package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/luft"
)

// ModelChoice names one model at one provider. A chat without a choice
// follows the default in Settings.
type ModelChoice struct {
	Provider config.ProviderKind `json:"provider"`
	Model    string              `json:"model"`
}

// ChatModel is the model the next message in a chat will use.
type ChatModel struct {
	ModelChoice
	Default bool `json:"default"`
}

// ModelOption is a model the user can pick. Prices are US dollars per million tokens.
type ModelOption struct {
	ModelChoice
	Name        string  `json:"name"`
	Context     int     `json:"context,omitempty"`
	InputPrice  float64 `json:"input_price,omitempty"`
	OutputPrice float64 `json:"output_price,omitempty"`
	Images      bool    `json:"images"`
	Created     int64   `json:"created,omitempty"`
	tools       bool
}

const openRouterModels = "https://openrouter.ai/api/v1/models"

var openRouterID = regexp.MustCompile(`^~?[a-zA-Z0-9][a-zA-Z0-9._-]*/[a-zA-Z0-9][a-zA-Z0-9._:-]*$`)
var errModelChoice = errors.New("choose a model from the list")

// modelCatalog caches OpenRouter's public model list. The request carries no
// credentials and nothing about the user.
type modelCatalog struct {
	mu    sync.Mutex
	items []ModelOption
	next  time.Time
	err   error
}

func (e *Engine) openRouterCatalog(ctx context.Context) ([]ModelOption, error) {
	c := &e.catalog
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.next) {
		return c.items, c.err
	}
	items, err := e.fetchCatalog(ctx)
	if err != nil {
		// Keep the last good list, and don't delay every message while offline.
		c.err, c.next = errors.New("could not load the OpenRouter model list"), time.Now().Add(2*time.Minute)
		return c.items, c.err
	}
	c.items, c.err, c.next = items, nil, time.Now().Add(time.Hour)
	return c.items, nil
}

func (e *Engine) fetchCatalog(ctx context.Context) ([]ModelOption, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, openRouterModels, nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Transport: e.WebTransport}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("model list: HTTP %d", res.StatusCode)
	}
	var list struct {
		Data []struct {
			ID, Name     string
			Created      int64
			Context      int `json:"context_length"`
			Architecture struct {
				Input  []string `json:"input_modalities"`
				Output []string `json:"output_modalities"`
			}
			Pricing    struct{ Prompt, Completion string }
			Parameters []string `json:"supported_parameters"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&list); err != nil {
		return nil, err
	}
	perMillion := func(v string) float64 {
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || n < 0 { // -1 means the price varies by route
			return 0
		}
		return n * 1e6
	}
	var out []ModelOption
	for _, m := range list.Data {
		if !openRouterID.MatchString(m.ID) || len(m.ID) > 150 || !slices.Equal(m.Architecture.Output, []string{"text"}) {
			continue
		}
		if m.Name == "" {
			m.Name = m.ID
		}
		out = append(out, ModelOption{
			ModelChoice: ModelChoice{config.ProviderOpenRouter, m.ID},
			Name:        oneLine(m.Name, 120), Context: m.Context, Created: m.Created,
			InputPrice: perMillion(m.Pricing.Prompt), OutputPrice: perMillion(m.Pricing.Completion),
			Images: slices.Contains(m.Architecture.Input, "image"),
			tools:  slices.Contains(m.Parameters, "tools"),
		})
	}
	if len(out) == 0 {
		return nil, errors.New("empty model list")
	}
	return out, nil
}

// Models lists what the user can choose now. Chat depends on tools, so
// OpenRouter models without tool support are left out.
func (e *Engine) Models(ctx context.Context) ([]ModelOption, error) {
	cfg := e.Settings.Get()
	out := []ModelOption{}
	if plan := e.ChatGPT.State(); plan.Active != "" {
		for _, m := range plan.Models {
			out = append(out, ModelOption{ModelChoice: ModelChoice{config.ProviderChatGPT, m.Slug}, Name: m.Name, Images: true})
		}
	}
	if cfg.LocalBaseURL != "" && cfg.LocalModel != "" {
		out = append(out, ModelOption{ModelChoice: ModelChoice{config.ProviderLocal, cfg.LocalModel}, Name: cfg.LocalModel, Images: true})
	}
	if cfg.EffectiveOpenRouterKey() == "" {
		return out, nil
	}
	catalog, err := e.openRouterCatalog(ctx)
	for _, m := range catalog {
		if m.tools {
			out = append(out, m)
		}
	}
	return out, err
}

func (e *Engine) checkChoice(c ModelChoice) error {
	switch c.Provider {
	case config.ProviderOpenRouter:
		if len(c.Model) > 150 || !openRouterID.MatchString(c.Model) {
			return errModelChoice
		}
	case config.ProviderChatGPT:
		if !e.ChatGPT.Supports(c.Model) {
			return errModelChoice
		}
	case config.ProviderLocal:
	default:
		return errModelChoice
	}
	return nil
}

// apply redirects one conversation. Saved settings never change here.
func (c ModelChoice) apply(cfg config.Settings) config.Settings {
	if c.Provider == "" {
		return cfg
	}
	cfg.DefaultProvider, cfg.Provider = cfg.Provider, c.Provider
	switch c.Provider {
	case config.ProviderOpenRouter:
		cfg.OpenRouterModel = c.Model
	case config.ProviderChatGPT:
		cfg.ChatGPTModel = c.Model
	}
	return cfg
}

// providerChanged reports whether Settings switched providers since cfg was
// taken. A chat's own model is not a change.
func (e *Engine) providerChanged(cfg config.Settings) bool {
	was := cfg.DefaultProvider
	if was == "" {
		was = cfg.Provider
	}
	return e.Settings.Get().Provider != was
}

func sessionModel(s *luft.Session) ModelChoice {
	c, _ := luft.GetState[ModelChoice](s, "model")
	return c
}

// SetChatModel picks the model for one chat. An empty provider restores the default.
func (e *Engine) SetChatModel(ctx context.Context, session string, c ModelChoice) error {
	if session == "" {
		session = MainSession
	}
	if !e.sessionAllowed(session) {
		return ErrSession
	}
	if c.Provider == "" {
		c = ModelChoice{}
	} else if err := e.checkChoice(c); err != nil {
		return err
	}
	if c.Provider == config.ProviderLocal {
		c.Model = "" // Always the local model in Settings.
	}
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	s, err := luft.Load(ctx, e.Sessions, session)
	if err != nil {
		return err
	}
	if c.Provider == "" {
		delete(s.State, "model")
	} else if err := luft.SetState(s, "model", c); err != nil {
		return err
	}
	if err := luft.Save(ctx, e.Sessions, s); err != nil {
		return err
	}
	e.publish(WireEvent{Type: "state_changed", SessionID: session})
	return nil
}

func (e *Engine) ChatModel(ctx context.Context, session string) ChatModel {
	cfg := e.Settings.Get()
	var c ModelChoice
	if session == "" {
		session = MainSession
	}
	if e.sessionAllowed(session) {
		if s, err := luft.Load(ctx, e.Sessions, session); err == nil {
			c = sessionModel(s)
		}
	}
	return ChatModel{e.resolved(c.apply(cfg)), c.Provider == ""}
}

// modelProblem turns a provider failure into something the user can act on.
func modelProblem(err error) string {
	var api *luft.APIError
	if !errors.As(err, &api) {
		return err.Error()
	}
	switch api.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "The model provider refused the request. Check your key or sign-in in Settings, or pick another model. " + oneLine(api.Message, 200)
	case http.StatusPaymentRequired:
		return "Your provider account is out of credit. Add credit or pick another model."
	case http.StatusNotFound:
		return "This model isn't available right now. Pick another one."
	case http.StatusTooManyRequests:
		return "This model is over its usage limit. Wait a little or pick another model."
	}
	if api.StatusCode >= 500 {
		return "The model provider is having trouble. Retry, or pick another model."
	}
	return "The model provider reported a problem: " + oneLine(api.Message, 300)
}

func (e *Engine) resolved(cfg config.Settings) ModelChoice {
	c := ModelChoice{Provider: cfg.Provider}
	switch cfg.Provider {
	case config.ProviderOpenRouter:
		c.Model = cfg.OpenRouterModel
	case config.ProviderLocal:
		c.Model = cfg.LocalModel
	case config.ProviderChatGPT:
		if c.Model = cfg.ChatGPTModel; c.Model == "" {
			c.Model = e.ChatGPT.State().Model
		}
	}
	return c
}
