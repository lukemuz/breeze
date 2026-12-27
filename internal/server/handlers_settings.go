package server

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/agents"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/engine"
)

type settingsPatch struct {
	AIBriefing            *bool                `json:"ai_briefing"`
	BriefingProvider      *config.ProviderKind `json:"briefing_provider"`
	LocalAPIKey           *string              `json:"local_api_key"`
	ClearLocalAPIKey      bool                 `json:"clear_local_api_key"`
	Provider              *config.ProviderKind `json:"provider"`
	OpenRouterModel       *string              `json:"openrouter_model"`
	FavoriteModels        *[]string            `json:"favorite_models"`
	OpenRouterAPIKey      *string              `json:"openrouter_api_key"`
	ClearOpenRouterAPIKey bool                 `json:"clear_openrouter_api_key"`
	LocalBaseURL          *string              `json:"local_base_url"`
	LocalModel            *string              `json:"local_model"`
	CompanionName         *string              `json:"companion_name"`
	Agent                 *struct {
		ID    string  `json:"id"`
		On    *bool   `json:"on"`
		Model *string `json:"model"`
	} `json:"agent"`
	Notify *struct {
		AppURL         *string `json:"app_url"`
		IncludeDetails *bool   `json:"include_details"`
		QuietStart     *string `json:"quiet_start"`
		QuietEnd       *string `json:"quiet_end"`
	} `json:"notify"`
	Search *struct {
		Mode       *config.SearchMode `json:"mode"`
		BraveKey   *string            `json:"brave_api_key"`
		ClearBrave bool               `json:"clear_brave_api_key"`
	} `json:"search"`
	Voice *struct {
		STTBaseURL  *string `json:"stt_base_url"`
		STTModel    *string `json:"stt_model"`
		STTAPIKey   *string `json:"stt_api_key"`
		ClearSTTKey bool    `json:"clear_stt_api_key"`
		AutoSend    *bool   `json:"auto_send"`
	} `json:"voice"`
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.engine.Settings.Get().Public())
}

func validClock(v string) bool {
	if v == "" {
		return true
	}
	_, err := time.Parse("15:04", v)
	return err == nil
}

func (s *Server) handleSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	var req settingsPatch
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Validate before mutating.
	if req.Provider != nil && !req.Provider.Valid() {
		writeError(w, http.StatusBadRequest, "choose a provider from Settings")
		return
	}
	if req.BriefingProvider != nil && *req.BriefingProvider != "" && (!req.BriefingProvider.Valid() || req.BriefingProvider.IsCLI()) {
		writeError(w, http.StatusBadRequest, "choose ChatGPT, OpenRouter or local for the daily briefing")
		return
	}
	// An agent runs on this computer, so chats (including those from a paired
	// phone) can only use one the user turned on.
	on := func(id string) bool { return s.engine.Settings.Get().Agents[id].On }
	if a := req.Agent; a != nil {
		if !config.ProviderKind(a.ID).IsCLI() {
			writeError(w, http.StatusBadRequest, "choose an agent from Settings")
			return
		}
		if a.Model != nil {
			models, _ := s.engine.AgentModels(r.Context(), config.ProviderKind(a.ID))
			if !slices.ContainsFunc(models, func(m engine.ModelOption) bool { return m.Model == *a.Model }) {
				writeError(w, http.StatusBadRequest, "choose one of this agent's models")
				return
			}
		}
	}
	if p := req.Provider; p != nil && p.IsCLI() {
		enabled := on(string(*p))
		if a := req.Agent; a != nil && a.ID == string(*p) && a.On != nil {
			enabled = *a.On
		}
		if _, err := agents.Find(*p); err != nil || !enabled {
			writeError(w, http.StatusBadRequest, "install this agent and turn it on first")
			return
		}
	}
	if f := req.FavoriteModels; f != nil {
		if len(*f) > 40 || slices.ContainsFunc(*f, func(v string) bool { return v == "" || len(v) > 200 }) {
			writeError(w, http.StatusBadRequest, "keep up to 40 favorite models")
			return
		}
	}
	if n := req.Notify; n != nil {
		if (n.QuietStart != nil && !validClock(strings.TrimSpace(*n.QuietStart))) || (n.QuietEnd != nil && !validClock(strings.TrimSpace(*n.QuietEnd))) {
			writeError(w, http.StatusBadRequest, "quiet hours must be HH:MM (24h)")
			return
		}
		if n.AppURL != nil && strings.TrimSpace(*n.AppURL) != "" {
			u := strings.TrimSpace(*n.AppURL)
			if v, err := url.Parse(u); err != nil || v.Scheme != "https" || v.Host == "" || v.User != nil || strings.Trim(v.Path, "/") != "" || v.RawQuery != "" || v.Fragment != "" {
				writeError(w, http.StatusBadRequest, "enter an address like https://breeze.example.com")
				return
			}
		}
	}
	if v := req.Voice; v != nil && v.STTBaseURL != nil && strings.TrimSpace(*v.STTBaseURL) != "" {
		u := strings.TrimSpace(*v.STTBaseURL)
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			writeError(w, http.StatusBadRequest, "stt_base_url must start with https:// or http://")
			return
		}
	}

	if v := req.Search; v != nil {
		saved := s.engine.Settings.Get().Search.BraveAPIKey != "" && !v.ClearBrave
		if v.Mode != nil {
			switch *v.Mode {
			case config.SearchAuto, config.SearchExa, config.SearchOff:
			case config.SearchBrave:
				if !saved && (v.BraveKey == nil || strings.TrimSpace(*v.BraveKey) == "") {
					writeError(w, http.StatusBadRequest, "add a Brave Search API key first")
					return
				}
			default:
				writeError(w, http.StatusBadRequest, "choose automatic, exa, brave or off")
				return
			}
		}
	}

	set := func(dst *string, v *string) {
		if v != nil && strings.TrimSpace(*v) != "" {
			*dst = strings.TrimSpace(*v)
		}
	}
	updated, err := s.engine.Settings.Update(func(cfg *config.Settings) {
		if req.Provider != nil {
			cfg.Provider = *req.Provider
		}
		if req.BriefingProvider != nil {
			cfg.BriefingProvider = *req.BriefingProvider
		} else if req.AIBriefing != nil {
			cfg.BriefingProvider = ""
			if *req.AIBriefing && !cfg.Provider.IsCLI() {
				cfg.BriefingProvider = cfg.Provider
			}
		}
		set(&cfg.OpenRouterModel, req.OpenRouterModel)
		if req.FavoriteModels != nil {
			cfg.FavoriteModels = *req.FavoriteModels
		}
		set(&cfg.OpenRouterAPIKey, req.OpenRouterAPIKey)
		if req.ClearOpenRouterAPIKey {
			cfg.OpenRouterAPIKey = ""
		}
		if req.LocalBaseURL != nil && strings.TrimSpace(*req.LocalBaseURL) != "" && strings.TrimSpace(*req.LocalBaseURL) != cfg.LocalBaseURL {
			cfg.LocalAPIKey = ""
		}
		set(&cfg.LocalBaseURL, req.LocalBaseURL)
		set(&cfg.LocalAPIKey, req.LocalAPIKey)
		if req.ClearLocalAPIKey {
			cfg.LocalAPIKey = ""
		}
		set(&cfg.LocalModel, req.LocalModel)
		set(&cfg.CompanionName, req.CompanionName)
		if a := req.Agent; a != nil {
			cur := cfg.Agents[a.ID]
			if a.On != nil {
				cur.On = *a.On
			}
			if a.Model != nil {
				cur.Model = *a.Model
			}
			if cfg.Agents == nil {
				cfg.Agents = map[string]config.AgentConfig{}
			}
			cfg.Agents[a.ID] = cur
		}
		if n := req.Notify; n != nil {
			if n.AppURL != nil {
				cfg.Notify.AppURL = strings.TrimRight(strings.TrimSpace(*n.AppURL), "/")
			}
			if n.IncludeDetails != nil {
				cfg.Notify.IncludeDetails = *n.IncludeDetails
			}
			if n.QuietStart != nil {
				cfg.Notify.QuietStart = strings.TrimSpace(*n.QuietStart)
			}
			if n.QuietEnd != nil {
				cfg.Notify.QuietEnd = strings.TrimSpace(*n.QuietEnd)
			}
		}
		if v := req.Search; v != nil {
			if v.Mode != nil {
				cfg.Search.Mode = *v.Mode
			}
			set(&cfg.Search.BraveAPIKey, v.BraveKey)
			if v.ClearBrave {
				cfg.Search.BraveAPIKey = ""
				if cfg.Search.Mode == config.SearchBrave {
					cfg.Search.Mode = config.SearchAuto
				}
			}
		}
		if v := req.Voice; v != nil {
			if v.STTBaseURL != nil {
				nextURL := strings.TrimRight(strings.TrimSpace(*v.STTBaseURL), "/")
				if cfg.Voice.STTBaseURL != nextURL {
					cfg.Voice.STTAPIKey = ""
				}
				cfg.Voice.STTBaseURL = nextURL
			}
			if v.STTModel != nil {
				cfg.Voice.STTModel = strings.TrimSpace(*v.STTModel)
			}
			set(&cfg.Voice.STTAPIKey, v.STTAPIKey)
			if v.ClearSTTKey {
				cfg.Voice.STTAPIKey = ""
			}
			if v.AutoSend != nil {
				cfg.Voice.AutoSend = *v.AutoSend
			}
		}
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, http.StatusOK, map[string]any{"settings": updated.Public()})
}
