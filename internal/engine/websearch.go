package engine

import (
	"context"
	"errors"
	"net/http"

	"github.com/lukemuz/breeze/internal/chatgpt"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/websearch"
	"github.com/lukemuz/luft"
	"github.com/lukemuz/luft/providers/openrouter"
)

const searchPrompt = "\nWeb search is on. Search before answering when the answer depends on recent events, prices, schedules, versions, people or places, or when you are not sure. Do not say you lack current information without searching. Skip it for casual talk, writing help and settled facts. Put only public terms in a query, never names, addresses or other details from the user's notes, mail or calendar. Link the pages you relied on in Markdown.\n"

// webSearch picks who searches the web for a chat. Providers that can search
// do it themselves. The rest, including local models, get a Breeze tool.
func (e *Engine) webSearch(cfg config.Settings) (hosted []luft.ProviderTool, local *luft.ToolBinding) {
	mode := cfg.Search.Mode
	if mode == config.SearchOff || cfg.Provider == config.ProviderMock {
		return nil, nil
	}
	if mode == config.SearchAuto {
		switch cfg.Provider {
		case config.ProviderOpenRouter:
			if e.searchRefused(cfg) {
				break
			}
			// The cap bounds what one reply can spend.
			return []luft.ProviderTool{{Provider: openrouter.ProviderTag, Raw: []byte(`{"type":"openrouter:web_search","parameters":{"max_uses":5}}`)}}, nil
		case config.ProviderChatGPT:
			if !e.searchRefused(cfg) {
				return []luft.ProviderTool{chatgpt.WebSearch()}, nil
			}
		}
	}
	client := websearch.Client{Transport: e.SearchTransport}
	if mode != config.SearchExa {
		client.BraveKey = cfg.Search.BraveAPIKey
	}
	t, fn := luft.NewTypedTool("web_search",
		"Search the public web. Returns titles, links and excerpts. Use web_fetch to read a page in full.",
		luft.Object(luft.String("query", "Public search terms or a short question", luft.Required())),
		func(ctx context.Context, in struct{ Query string }) (string, error) {
			return client.Search(ctx, in.Query)
		})
	return nil, &luft.ToolBinding{Tool: t, Func: fn, Meta: luft.ToolMetadata{Source: "web", ReadOnly: true, Network: true}}
}

// Hosted search depends on the model and account. Once refused, that model
// uses Breeze's search until restart.
func (e *Engine) searchRefused(cfg config.Settings) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.noSearch[e.resolved(cfg)]
}

// searchProblem reports whether a provider turned down a request that asked
// for its search. Another provider problem fails the second attempt too.
func searchProblem(err error) bool {
	var api *luft.APIError
	return errors.Is(err, chatgpt.ErrNoSearch) || errors.As(err, &api) && (api.StatusCode == http.StatusBadRequest || api.StatusCode == http.StatusNotFound)
}

func (e *Engine) refuseSearch(cfg config.Settings) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.noSearch == nil {
		e.noSearch = map[ModelChoice]bool{}
	}
	e.noSearch[e.resolved(cfg)] = true
}
