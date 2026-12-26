package server

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/engine"
)

type settingsPatch struct {
	AIBriefing            *bool                `json:"ai_briefing"`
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
	PreferredWorker       *string              `json:"preferred_worker"`
	WorkspaceRoot         *string              `json:"workspace_root"`
	ToggleWorker          *struct {
		ChatModel       *string            `json:"chat_model"`
		Chat            *bool              `json:"chat"`
		ID              string             `json:"id"`
		Enabled         *bool              `json:"enabled"`
		Mode            *config.WorkerMode `json:"mode"`
		ShareReads      *bool              `json:"share_reads"`
		RequireApproval *bool              `json:"require_approval"`
		TimeoutMinutes  *int               `json:"timeout_minutes"`
	} `json:"toggle_worker"`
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
	var workspace string
	if req.WorkspaceRoot != nil {
		ws := strings.TrimSpace(*req.WorkspaceRoot)
		if strings.HasPrefix(ws, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				ws = filepath.Join(home, ws[2:])
			}
		}
		abs, err := filepath.Abs(ws)
		if err != nil || ws == "" {
			writeError(w, http.StatusBadRequest, "workspace_root must be a directory path")
			return
		}
		if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("workspace_root %q is not an existing directory", abs))
			return
		}
		workspace = abs
	}
	if t := req.ToggleWorker; t != nil && t.ChatModel != nil {
		models, _ := s.engine.AgentModels(r.Context(), config.ProviderKind(t.ID))
		if !slices.ContainsFunc(models, func(m engine.ModelOption) bool { return m.Model == *t.ChatModel }) {
			writeError(w, 400, "Choose an available agent model.")
			return
		}
	}
	if req.Provider != nil && !req.Provider.Valid() {
		writeError(w, http.StatusBadRequest, "choose a provider from Settings")
		return
	}
	// A host must explicitly opt in before any chat (including a paired
	// phone) can start a native session. Delegation is a separate permission.
	cfg := s.engine.Settings.Get()
	if t := req.ToggleWorker; t != nil && t.Chat != nil {
		if !config.ProviderKind(t.ID).IsCLI() {
			writeError(w, 400, "this CLI cannot run chat")
			return
		}
	}
	if req.Provider != nil && req.Provider.IsCLI() {
		id := string(*req.Provider)
		enabled := cfg.Workers[id].Chat
		if t := req.ToggleWorker; t != nil && t.ID == id && t.Chat != nil {
			enabled = *t.Chat
		}
		available := false
		for _, info := range s.engine.Workers.Detect(cfg) {
			if info.ID == id {
				available = info.Enabled && info.Installed
			}
		}
		if !available || !enabled {
			writeError(w, 400, "enable chat for an installed CLI on the host first")
			return
		}
	}
	if req.PreferredWorker != nil && *req.PreferredWorker != "" {
		found := false
		for _, w := range s.engine.Workers.Detect(s.engine.Settings.Get()) {
			if w.ID == *req.PreferredWorker && w.Installed && w.Enabled {
				found = true
			}
		}
		if !found {
			writeError(w, 400, "choose an installed, enabled CLI")
			return
		}
	}
	if t := req.ToggleWorker; t != nil && t.ShareReads != nil && t.ID != "claude" && t.ID != "codex" {
		writeError(w, 400, "this worker does not support Breeze tools")
		return
	}
	if req.ToggleWorker != nil && req.ToggleWorker.TimeoutMinutes != nil {
		if n := *req.ToggleWorker.TimeoutMinutes; n < 1 || n > 240 {
			writeError(w, http.StatusBadRequest, "timeout_minutes must be between 1 and 240")
			return
		}
	}
	if req.ToggleWorker != nil && req.ToggleWorker.Mode != nil {
		switch *req.ToggleWorker.Mode {
		case config.WorkerModeReadOnly, config.WorkerModePlan, config.WorkerModeAcceptEdits:
		default:
			writeError(w, http.StatusBadRequest, "worker mode must be read-only, plan or accept-edits")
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
		if req.AIBriefing != nil {
			cfg.BriefingProvider = ""
			if *req.AIBriefing && !cfg.Provider.IsCLI() {
				cfg.BriefingProvider = cfg.Provider
			}
		}
		if req.PreferredWorker != nil {
			cfg.PreferredWorker = *req.PreferredWorker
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
		if workspace != "" {
			cfg.WorkspaceRoot = workspace
		}
		if t := req.ToggleWorker; t != nil && t.ID != "" {
			cur := cfg.Workers[t.ID]
			if t.ChatModel != nil {
				cur.ChatModel = *t.ChatModel
			}
			if cur.Mode == "" {
				cur.Mode = config.WorkerModeReadOnly
			}
			if t.Enabled != nil {
				cur.Enabled = *t.Enabled
				if !cur.Enabled && cfg.PreferredWorker == t.ID {
					cfg.PreferredWorker = ""
				}
			}
			if t.Mode != nil {
				cur.Mode = *t.Mode
			}
			if t.Chat != nil {
				cur.Chat = *t.Chat
			}
			if !cur.Enabled {
				cur.Chat = false
			}
			if t.ShareReads != nil {
				cur.ShareReads = *t.ShareReads
			}
			if t.RequireApproval != nil {
				cur.RequireApproval = *t.RequireApproval
			}
			if t.TimeoutMinutes != nil {
				cur.TimeoutMinutes = *t.TimeoutMinutes
			}
			if cfg.Workers == nil {
				cfg.Workers = map[string]config.WorkerConfig{}
			}
			cfg.Workers[t.ID] = cur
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
