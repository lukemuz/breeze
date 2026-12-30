package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/agents"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/luft"
)

type ModelChoice = config.ModelChoice

// ChatModel is the model the next message in a chat will use.
type ChatModel struct {
	ModelChoice
	Default bool `json:"default"`
	// Effort is empty while the model decides.
	Effort string `json:"effort,omitempty"`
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
	// Efforts are the levels of how hard it can think, lowest first.
	Efforts []string `json:"efforts,omitempty"`
	tools   bool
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
			ModelChoice: ModelChoice{Provider: config.ProviderOpenRouter, Model: m.ID},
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

// Models lists what the user can choose now, without the providers they hid.
// Chat depends on tools, so OpenRouter models without tool support are left out.
func (e *Engine) Models(ctx context.Context) ([]ModelOption, error) {
	cfg := e.Settings.Get()
	hidden := func(p config.ProviderKind) bool { return slices.Contains(cfg.HiddenProviders, p) }
	// Starting an agent or asking a server takes a moment, so ask all at once.
	var sources []func() ([]ModelOption, error)
	if plan := e.ChatGPT.State(); plan.Active != "" && !hidden(config.ProviderChatGPT) {
		sources = append(sources, func() (out []ModelOption, _ error) {
			for _, m := range plan.Models {
				out = append(out, ModelOption{ModelChoice: ModelChoice{Provider: config.ProviderChatGPT, Model: m.Slug}, Name: m.Name, Images: true})
			}
			return out, nil
		})
	}
	if cfg.LocalBaseURL != "" && !hidden(config.ProviderLocal) {
		sources = append(sources, func() ([]ModelOption, error) { return e.localModels(ctx, cfg), nil })
	}
	for _, a := range agents.Installed() {
		if cfg.Agents[string(a.Kind)].On && !hidden(a.Kind) {
			sources = append(sources, func() ([]ModelOption, error) { return e.AgentModels(ctx, a.Kind) })
		}
	}
	if cfg.EffectiveOpenRouterKey() != "" && !hidden(config.ProviderOpenRouter) {
		sources = append(sources, func() ([]ModelOption, error) {
			catalog, err := e.openRouterCatalog(ctx)
			return slices.DeleteFunc(slices.Clone(catalog), func(m ModelOption) bool { return !m.tools }), err
		})
	}
	lists, errs := make([][]ModelOption, len(sources)), make([]error, len(sources))
	var wg sync.WaitGroup
	for i, list := range sources {
		wg.Go(func() { lists[i], errs[i] = list() })
	}
	wg.Wait()
	return append([]ModelOption{}, slices.Concat(lists...)...), errors.Join(errs...)
}

// HideModels leaves a provider out of the model picker, or brings it back.
// Chats that already use it keep it.
func (e *Engine) HideModels(p config.ProviderKind, hide bool) error {
	if !p.Valid() {
		return errModelChoice
	}
	_, err := e.Settings.Update(func(cfg *config.Settings) {
		list := slices.DeleteFunc(slices.Clone(cfg.HiddenProviders), func(v config.ProviderKind) bool { return v == p })
		if hide {
			list = append(list, p)
		}
		cfg.HiddenProviders = list
	})
	if err == nil {
		e.Changed()
	}
	return err
}

func localRoot(base string) string {
	return strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(base), "/"), "/v1")
}

func localHTTPClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// localModels asks the configured OpenAI-compatible server which models it
// serves. If the server is unreachable or returns none, it falls back to the
// single model named in Settings.
func (e *Engine) localModels(ctx context.Context, cfg config.Settings) []ModelOption {
	root := localRoot(cfg.LocalBaseURL)
	if root == "" {
		return nil
	}
	fallback := func() []ModelOption {
		if cfg.LocalModel == "" {
			return nil
		}
		return []ModelOption{{ModelChoice: ModelChoice{Provider: config.ProviderLocal, Model: cfg.LocalModel}, Name: cfg.LocalModel, Images: true}}
	}
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, root+"/v1/models", nil)
	if err != nil {
		return fallback()
	}
	if cfg.LocalAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.LocalAPIKey)
	}
	res, err := localHTTPClient().Do(req)
	if err != nil {
		return fallback()
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fallback()
	}
	var list struct {
		Data []struct {
			ID            string `json:"id"`
			ContextLength int    `json:"context_length"`
			Architecture  struct {
				Input []string `json:"input_modalities"`
			} `json:"architecture"`
			Meta struct {
				Context int `json:"n_ctx"`
			} `json:"meta"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&list); err != nil {
		return fallback()
	}
	seen := map[string]bool{}
	var out []ModelOption
	for _, m := range list.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" || len(id) > 200 || strings.ContainsAny(id, "\r\n\x00") || seen[id] {
			continue
		}
		seen[id] = true
		images := len(m.Architecture.Input) == 0 || slices.Contains(m.Architecture.Input, "image")
		out = append(out, ModelOption{
			ModelChoice: ModelChoice{Provider: config.ProviderLocal, Model: id},
			Name:        id,
			Context:     cmp.Or(m.ContextLength, m.Meta.Context),
			Images:      images,
		})
	}
	if len(out) == 0 {
		return fallback()
	}
	if idx := slices.IndexFunc(out, func(o ModelOption) bool { return o.Model == cfg.LocalModel }); idx > 0 {
		def := out[idx]
		copy(out[1:idx+1], out[:idx])
		out[0] = def
	}
	return out
}

func (e *Engine) AgentModels(ctx context.Context, provider config.ProviderKind) ([]ModelOption, error) {
	agent, err := e.agentFor(provider)
	if err != nil {
		return nil, err
	}
	c := e.agentCatalogs[provider]
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.next) {
		return c.items, c.err
	}
	c.items = []ModelOption{{ModelChoice: ModelChoice{Provider: provider, Model: agents.Default}, Name: agent.Name, Images: true}}
	models, err := agent.Models(ctx)
	c.err = err
	c.next = time.Now().Add(5 * time.Minute)
	if err != nil {
		c.next = time.Now().Add(10 * time.Second)
	} else {
		for _, model := range models {
			if base, _ := agents.SplitEffort(provider, model.ID); base == "" && len(model.Efforts) > 0 {
				model.Efforts = append([]string{autoEffort}, model.Efforts...)
			}
			if model.ID == agents.Default {
				c.items[0].Efforts = model.Efforts
				continue
			}
			c.items = append(c.items, ModelOption{ModelChoice: ModelChoice{Provider: provider, Model: model.ID}, Name: model.Name, Images: true, Efforts: model.Efforts})
		}
	}
	return c.items, c.err
}

// autoEffort leaves the effort to the agent. A model that has only one level
// does not offer it.
const autoEffort = "auto"

// efforts lists the levels a model offers. Only installed agents say.
func (e *Engine) efforts(ctx context.Context, m ModelChoice) []string {
	if !m.Provider.IsCLI() {
		return nil
	}
	list, _ := e.AgentModels(ctx, m.Provider)
	for _, o := range list {
		if o.ModelChoice == m {
			return o.Efforts
		}
	}
	return nil
}

// ChatEfforts lists the levels of the model a chat uses.
func (e *Engine) ChatEfforts(ctx context.Context, session string) []string {
	return e.efforts(ctx, e.ChatModel(ctx, session).ModelChoice)
}

// SetChatEffort sets how hard a chat's model thinks from the next reply on.
func (e *Engine) SetChatEffort(ctx context.Context, session, level string) error {
	model := e.ChatModel(ctx, session).ModelChoice
	levels := e.efforts(ctx, model)
	if len(levels) == 0 {
		return errors.New("this model has no effort levels to choose from")
	}
	if !slices.Contains(levels, level) {
		return fmt.Errorf("choose one of %s", strings.Join(levels, ", "))
	}
	if base, _ := agents.SplitEffort(model.Provider, model.Model); base != "" {
		return e.SetChatModel(ctx, session, ModelChoice{Provider: model.Provider, Model: base + "-" + level})
	}
	return e.changeChat(ctx, session, func(chat *chats.Chat) error {
		chat.Effort = config.Effort{}
		if level != autoEffort {
			chat.Effort = config.Effort{Model: model, Level: level}
		}
		return nil
	})
}

func (e *Engine) checkChoice(ctx context.Context, c ModelChoice) error {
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
		if len(c.Model) > 200 || strings.ContainsAny(c.Model, "\r\n\x00") {
			return errModelChoice
		}
	case config.ProviderAntigravity, config.ProviderClaudeCode, config.ProviderCodex:
		list, _ := e.AgentModels(ctx, c.Provider)
		if !slices.ContainsFunc(list, func(o ModelOption) bool { return o.ModelChoice == c }) {
			return errModelChoice
		}
	default:
		return errModelChoice
	}
	return nil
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

// SetChatModel picks the model for one chat. An empty provider restores the default.
func (e *Engine) SetChatModel(ctx context.Context, session string, c ModelChoice) error {
	if c.Provider == "" {
		c = ModelChoice{}
	} else if err := e.checkChoice(ctx, c); err != nil {
		return err
	}
	// The effort goes along to another model of the same agent.
	model := e.resolved(c.Apply(e.Settings.Get()))
	levels := e.efforts(ctx, model)
	return e.changeChat(ctx, session, func(chat *chats.Chat) error {
		chat.Model = c
		if chat.Effort.Model.Provider == model.Provider && slices.Contains(levels, autoEffort) && slices.Contains(levels, chat.Effort.Level) {
			chat.Effort.Model = model
		}
		return nil
	})
}

func (e *Engine) ChatModel(ctx context.Context, session string) ChatModel {
	chat, _ := e.chat(ctx, session)
	model := e.resolved(chat.Model.Apply(e.Settings.Get()))
	_, level := agents.SplitEffort(model.Provider, model.Model)
	return ChatModel{model, chat.Model.Provider == "", cmp.Or(level, chat.Effort.For(model))}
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

func cliChoice(cfg config.Settings, p config.ProviderKind) ModelChoice {
	return ModelChoice{Provider: p, Model: cmp.Or(cfg.Agents[string(p)].Model, agents.Default)}
}

func (e *Engine) resolved(cfg config.Settings) ModelChoice {
	if cfg.Provider.IsCLI() {
		return cliChoice(cfg, cfg.Provider)
	}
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
