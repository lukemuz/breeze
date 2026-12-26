package config

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/lukemuz/breeze/internal/keystore"
	"github.com/lukemuz/breeze/internal/localfile"
)

// ProviderKind identifies which LLM backend drives the companion brain.
type ProviderKind string

const (
	ProviderChatGPT     ProviderKind = "chatgpt"
	ProviderOpenRouter  ProviderKind = "openrouter"
	ProviderLocal       ProviderKind = "local"
	ProviderClaudeCode  ProviderKind = "claude"
	ProviderAntigravity ProviderKind = "agy"
)

func (p ProviderKind) Valid() bool {
	return p == ProviderChatGPT || p == ProviderOpenRouter || p == ProviderLocal || p.IsCLI()
}

// CLI providers use the matching worker ID, but have separate chat permissions.
func (p ProviderKind) IsCLI() bool {
	return p == ProviderClaudeCode || p == ProviderAntigravity
}

// WorkerMode controls what permissions a delegated CLI worker runs with.
type WorkerMode string

const (
	WorkerModeReadOnly    WorkerMode = "read-only"
	WorkerModePlan        WorkerMode = "plan"
	WorkerModeAcceptEdits WorkerMode = "accept-edits"
)

// WorkerConfig holds per-CLI delegation settings.
type WorkerConfig struct {
	ChatModel       string     `json:"chat_model,omitempty"`
	Chat            bool       `json:"chat,omitempty"`
	Enabled         bool       `json:"enabled"`
	Mode            WorkerMode `json:"mode"`
	ShareReads      bool       `json:"share_reads,omitempty"`
	RequireApproval bool       `json:"require_approval"`
	Model           string     `json:"model,omitempty"`
	// TimeoutMinutes limits one delegated job; 0 means the default (30 minutes).
	TimeoutMinutes int `json:"timeout_minutes,omitempty"`
}

func (w WorkerConfig) EffectiveChatModel() string {
	if w.ChatModel != "" {
		return w.ChatModel
	}
	if w.Model != "" {
		return w.Model
	}
	return "default"
}

// Settings is the persistent runtime configuration for breezed.
// API keys can come from environment variables or be saved here for BYOK use.
type Settings struct {
	BriefingProvider ProviderKind `json:"briefing_provider,omitempty"`
	Provider         ProviderKind `json:"provider"`
	OpenRouterModel  string       `json:"openrouter_model"`
	// ChatGPTModel redirects one conversation. The default lives with the account.
	ChatGPTModel string `json:"-"`
	// DefaultProvider is the saved provider that a chat's own model replaced.
	DefaultProvider ProviderKind `json:"-"`
	// FavoriteModels are "provider:model" keys shown first in the picker.
	FavoriteModels   []string                `json:"favorite_models,omitempty"`
	OpenRouterAPIKey string                  `json:"openrouter_api_key,omitempty"`
	LocalBaseURL     string                  `json:"local_base_url"`
	LocalModel       string                  `json:"local_model"`
	LocalAPIKey      string                  `json:"local_api_key,omitempty"`
	PreferredWorker  string                  `json:"preferred_worker,omitempty"`
	WorkspaceRoot    string                  `json:"workspace_root"`
	Workers          map[string]WorkerConfig `json:"workers"`
	CompanionName    string                  `json:"companion_name"`
	Notify           NotifySettings          `json:"notify"`
	Voice            VoiceSettings           `json:"voice"`
	Search           SearchSettings          `json:"search"`
}

// SearchMode chooses who searches the web for a chat.
type SearchMode string

const (
	// SearchAuto uses the model provider's own search when it has one, then
	// Brave if a key is saved, then Exa.
	SearchAuto  SearchMode = ""
	SearchExa   SearchMode = "exa"
	SearchBrave SearchMode = "brave"
	SearchOff   SearchMode = "off"
)

type SearchSettings struct {
	Mode        SearchMode `json:"mode,omitempty"`
	BraveAPIKey string     `json:"brave_api_key,omitempty"`
}

type PublicSearch struct {
	Mode        SearchMode `json:"mode"`
	HasBraveKey bool       `json:"has_brave_key"`
}

// VoiceSettings configures optional local or hosted speech-to-text (OpenAI-compatible /v1/audio/transcriptions).
type VoiceSettings struct {
	STTBaseURL string `json:"stt_base_url,omitempty"`
	STTModel   string `json:"stt_model,omitempty"`
	STTAPIKey  string `json:"stt_api_key,omitempty"`
	AutoSend   bool   `json:"auto_send,omitempty"`
}

// PublicVoice is the redacted voice settings view.
type PublicVoice struct {
	STTBaseURL   string `json:"stt_base_url"`
	STTModel     string `json:"stt_model"`
	HasSTTAPIKey bool   `json:"has_stt_api_key"`
	AutoSend     bool   `json:"auto_send"`
}

// NotifySettings controls push notifications and how phones reach Breeze.
type NotifySettings struct {
	// AppURL is the HTTPS address phones use. Empty means Tailscale's.
	AppURL string `json:"app_url"`
	// IncludeDetails puts what Breeze found in the notification. Leave off to hide chat titles and messages.
	IncludeDetails bool `json:"include_details"`
	// QuietStart and QuietEnd ("22:00", "07:00") hold back pushes that are not urgent. Empty disables quiet hours.
	QuietStart string `json:"quiet_start"`
	QuietEnd   string `json:"quiet_end"`
}

// PublicSettings is the redacted view safe to expose over HTTP/UI.
type PublicSettings struct {
	AIBriefing          bool                    `json:"ai_briefing"`
	Provider            ProviderKind            `json:"provider"`
	OpenRouterModel     string                  `json:"openrouter_model"`
	FavoriteModels      []string                `json:"favorite_models"`
	HasLocalAPIKey      bool                    `json:"has_local_api_key"`
	HasOpenRouterAPIKey bool                    `json:"has_openrouter_api_key"`
	LocalBaseURL        string                  `json:"local_base_url"`
	LocalModel          string                  `json:"local_model"`
	PreferredWorker     string                  `json:"preferred_worker,omitempty"`
	WorkspaceRoot       string                  `json:"workspace_root"`
	Workers             map[string]WorkerConfig `json:"workers"`
	CompanionName       string                  `json:"companion_name"`
	Notify              NotifySettings          `json:"notify"`
	Voice               PublicVoice             `json:"voice"`
	Search              PublicSearch            `json:"search"`
}

// Default returns sensible defaults (OpenRouter primary, local Ollama/llama.cpp ready).
func Default(workspaceRoot string) Settings {
	provider := ProviderOpenRouter
	if v := ProviderKind(os.Getenv("BREEZE_PROVIDER")); v != "" {
		provider = v
		if !v.Valid() {
			provider = ""
		}
	}
	orModel := os.Getenv("BREEZE_OPENROUTER_MODEL")
	if orModel == "" {
		orModel = "google/gemini-2.5-flash"
	}
	localURL := os.Getenv("BREEZE_LOCAL_URL")
	if localURL == "" {
		localURL = "http://127.0.0.1:11434"
	}
	localModel := os.Getenv("BREEZE_LOCAL_MODEL")
	if localModel == "" {
		localModel = "qwen3:30b"
	}
	return Settings{
		Provider:        provider,
		OpenRouterModel: orModel,
		LocalBaseURL:    localURL,
		LocalModel:      localModel,
		WorkspaceRoot:   workspaceRoot,
		CompanionName:   "Breeze",
		Notify:          NotifySettings{},
		Workers: map[string]WorkerConfig{
			"agy": {
				Enabled:         true,
				Mode:            WorkerModePlan,
				RequireApproval: true,
			},
			"claude": {
				Enabled:         true,
				Mode:            WorkerModeReadOnly,
				RequireApproval: true,
			},
			"codex": {
				Enabled:         true,
				Mode:            WorkerModeReadOnly,
				RequireApproval: true,
			},
		},
	}
}

// EffectiveOpenRouterKey prefers an explicitly saved key, falling back to env.
func (s Settings) EffectiveOpenRouterKey() string {
	if s.OpenRouterAPIKey != "" {
		return s.OpenRouterAPIKey
	}
	return os.Getenv("OPENROUTER_API_KEY")
}

// Public strips secret material before sending to clients.
func (s Settings) Public() PublicSettings {
	workersCopy := make(map[string]WorkerConfig, len(s.Workers))
	for k, v := range s.Workers {
		workersCopy[k] = v
	}
	return PublicSettings{
		AIBriefing:          s.BriefingProvider != "" && s.Provider == s.BriefingProvider,
		Provider:            s.Provider,
		OpenRouterModel:     s.OpenRouterModel,
		FavoriteModels:      append([]string{}, s.FavoriteModels...),
		HasLocalAPIKey:      s.LocalAPIKey != "",
		HasOpenRouterAPIKey: s.EffectiveOpenRouterKey() != "",
		LocalBaseURL:        s.LocalBaseURL,
		LocalModel:          s.LocalModel,
		PreferredWorker:     s.PreferredWorker,
		WorkspaceRoot:       s.WorkspaceRoot,
		Workers:             workersCopy,
		CompanionName:       s.CompanionName,
		Notify:              s.Notify,
		Voice: PublicVoice{
			STTBaseURL:   s.Voice.STTBaseURL,
			STTModel:     s.Voice.STTModel,
			HasSTTAPIKey: s.Voice.STTAPIKey != "",
			AutoSend:     s.Voice.AutoSend,
		},
		Search: PublicSearch{Mode: s.Search.Mode, HasBraveKey: s.Search.BraveAPIKey != ""},
	}
}

// Store persists Settings atomically as JSON on disk.
type Store struct {
	mu       sync.RWMutex
	path     string
	settings Settings
	vault    string
	cipher   cipher.AEAD
}

// Keep preferences and sealed secrets in the same atomic replacement.
type diskSettings struct {
	Settings
	Vault  string `json:"vault,omitempty"`
	Sealed []byte `json:"sealed,omitempty"`
}

type secrets struct{ OpenRouter, Local, STT, Brave string }

func (s Settings) secrets() secrets {
	return secrets{s.OpenRouterAPIKey, s.LocalAPIKey, s.Voice.STTAPIKey, s.Search.BraveAPIKey}
}

func unlock(id string, create bool) (cipher.AEAD, error) {
	key, err := keystore.Key(context.Background(), id, create)
	if err != nil {
		return nil, fmt.Errorf("unlock settings: %w", err)
	}
	return keystore.Cipher(key)
}

// OpenStore loads settings from dataDir/settings.json or seeds defaults.
func OpenStore(dataDir, workspaceRoot string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(dataDir, "settings.json")
	s := Default(workspaceRoot)
	data, err := os.ReadFile(p)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		st := &Store{path: p, settings: s}
		if err := st.saveLocked(); err != nil {
			return nil, err
		}
		return st, nil
	}
	disk := diskSettings{Settings: s}
	if err := json.Unmarshal(data, &disk); err != nil {
		return nil, err
	}
	s = disk.Settings
	// A retired provider must never silently send old chats to another account.
	if !s.Provider.Valid() {
		s.Provider = ""
	}
	// Older versions persisted the local provider's built-in fallback.
	legacy := s.secrets() != (secrets{})
	if s.LocalAPIKey == "local" {
		s.LocalAPIKey = ""
	}
	st := &Store{path: p, vault: disk.Vault}
	if disk.Vault != "" || disk.Sealed != nil {
		if disk.Vault == "" || len(disk.Sealed) == 0 || legacy {
			return nil, errors.New("inconsistent sealed settings")
		}
		st.cipher, err = unlock(disk.Vault, false)
		if err != nil {
			return nil, err
		}
		raw, err := st.cipher.Open(nil, nil, disk.Sealed, []byte("settings/"+disk.Vault))
		var keys secrets
		if err != nil || json.Unmarshal(raw, &keys) != nil {
			return nil, errors.New("could not unlock saved settings credentials")
		}
		s.OpenRouterAPIKey, s.LocalAPIKey, s.Voice.STTAPIKey, s.Search.BraveAPIKey = keys.OpenRouter, keys.Local, keys.STT, keys.Brave
	}
	if s.Workers == nil {
		s.Workers = Default(workspaceRoot).Workers
	}
	if s.CompanionName == "" {
		s.CompanionName = "Breeze"
	}
	if s.WorkspaceRoot == "" {
		s.WorkspaceRoot = workspaceRoot
	}
	st.settings = s
	if legacy {
		if err = st.saveLocked(); err != nil {
			return nil, fmt.Errorf("migrate settings credentials: %w", err)
		}
	}
	return st, nil
}

// Get returns a copy of the current settings.
func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.settings
	cp.Workers = make(map[string]WorkerConfig, len(s.settings.Workers))
	for k, v := range s.settings.Workers {
		cp.Workers[k] = v
	}
	return cp
}

// Update mutates settings under lock and persists atomically.
func (s *Store) Update(fn func(*Settings)) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.settings
	s.settings.Workers = maps.Clone(prev.Workers)
	fn(&s.settings)
	if err := s.saveLocked(); err != nil {
		s.settings = prev
		return Settings{}, err
	}
	cp := s.settings
	cp.Workers = make(map[string]WorkerConfig, len(s.settings.Workers))
	for k, v := range s.settings.Workers {
		cp.Workers[k] = v
	}
	return cp, nil
}

func (s *Store) saveLocked() error {
	disk := diskSettings{Settings: s.settings}
	keys := disk.secrets()
	disk.OpenRouterAPIKey, disk.LocalAPIKey, disk.Voice.STTAPIKey, disk.Search.BraveAPIKey = "", "", "", ""
	if keys != (secrets{}) {
		if s.cipher == nil {
			id := rand.Text()
			aead, err := unlock(id, true)
			if err != nil {
				return err
			}
			s.vault, s.cipher = id, aead
		}
		raw, err := json.Marshal(keys)
		if err != nil {
			return err
		}
		disk.Vault = s.vault
		disk.Sealed = s.cipher.Seal(nil, nil, raw, []byte("settings/"+s.vault))
	}
	return localfile.Save(s.path, disk)
}

// TokenFile is the name of the API token file inside the data directory.
const TokenFile = "token"

// LoadOrCreateToken returns the API bearer token stored in dataDir/token,
// creating a random one (0600) on first use.
func LoadOrCreateToken(dataDir string) (string, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(dataDir, TokenFile)
	if b, err := os.ReadFile(p); err == nil {
		if tok := strings.TrimSpace(string(b)); tok != "" {
			return tok, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(raw[:])
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			// Lost a race with another process; use its token.
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return "", rerr
			}
			return strings.TrimSpace(string(b)), nil
		}
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString(tok + "\n"); err != nil {
		return "", err
	}
	return tok, nil
}

// ModelChoice names one model at one provider. A chat without a choice
// follows the default in Settings.
type ModelChoice struct {
	Provider ProviderKind `json:"provider"`
	Model    string       `json:"model"`
}

// Apply redirects one conversation. Saved settings never change here.
func (c ModelChoice) Apply(cfg Settings) Settings {
	if c.Provider == "" {
		return cfg
	}
	cfg.DefaultProvider, cfg.Provider = cfg.Provider, c.Provider
	switch c.Provider {
	case ProviderOpenRouter:
		cfg.OpenRouterModel = c.Model
	case ProviderChatGPT:
		cfg.ChatGPTModel = c.Model
	case ProviderAntigravity, ProviderClaudeCode:
		cfg.Workers = maps.Clone(cfg.Workers)
		w := cfg.Workers[string(c.Provider)]
		w.ChatModel = c.Model
		cfg.Workers[string(c.Provider)] = w
	}
	return cfg
}
