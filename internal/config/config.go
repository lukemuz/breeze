package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ProviderKind identifies which LLM backend drives the companion brain.
type ProviderKind string

const (
	ProviderOpenRouter ProviderKind = "openrouter"
	ProviderLocal      ProviderKind = "local"
	ProviderMock       ProviderKind = "mock"
)

// WorkerMode controls what permissions a delegated CLI worker runs with.
type WorkerMode string

const (
	WorkerModeReadOnly    WorkerMode = "read-only"
	WorkerModePlan        WorkerMode = "plan"
	WorkerModeAcceptEdits WorkerMode = "accept-edits"
)

// WorkerConfig holds per-CLI delegation settings.
type WorkerConfig struct {
	Enabled         bool       `json:"enabled"`
	Mode            WorkerMode `json:"mode"`
	RequireApproval bool       `json:"require_approval"`
	Model           string     `json:"model,omitempty"`
	// TimeoutMinutes limits one delegated job; 0 means the default (30 minutes).
	TimeoutMinutes int `json:"timeout_minutes,omitempty"`
}

// Settings is the persistent runtime configuration for breezed.
// API keys can come from environment variables or be saved here for BYOK use.
type Settings struct {
	Provider         ProviderKind            `json:"provider"`
	OpenRouterModel  string                  `json:"openrouter_model"`
	OpenRouterAPIKey string                  `json:"openrouter_api_key,omitempty"`
	LocalBaseURL     string                  `json:"local_base_url"`
	LocalModel       string                  `json:"local_model"`
	LocalAPIKey      string                  `json:"local_api_key,omitempty"`
	WorkspaceRoot    string                  `json:"workspace_root"`
	Workers          map[string]WorkerConfig `json:"workers"`
	CompanionName    string                  `json:"companion_name"`
	Notify           NotifySettings          `json:"notify"`
}

// NotifySettings configures push notifications (ntfy) for goals and approvals.
type NotifySettings struct {
	// NtfyURL is a full topic URL, e.g. https://ntfy.sh/my-secret-topic or a self-hosted server.
	NtfyURL string `json:"ntfy_url"`
	// NtfyToken is an optional access token for protected topics.
	NtfyToken string `json:"ntfy_token,omitempty"`
	// IncludeDetails sends goal summaries in the notification body. When false only titles are sent.
	IncludeDetails bool `json:"include_details"`
	// QuietStart and QuietEnd ("22:00", "07:00") suppress non-urgent pushes; empty disables quiet hours.
	QuietStart string `json:"quiet_start"`
	QuietEnd   string `json:"quiet_end"`
}

// PublicNotify is the redacted notification view.
type PublicNotify struct {
	NtfyURL        string `json:"ntfy_url"`
	HasNtfyToken   bool   `json:"has_ntfy_token"`
	IncludeDetails bool   `json:"include_details"`
	QuietStart     string `json:"quiet_start"`
	QuietEnd       string `json:"quiet_end"`
}

// PublicSettings is the redacted view safe to expose over HTTP/UI.
type PublicSettings struct {
	Provider            ProviderKind            `json:"provider"`
	OpenRouterModel     string                  `json:"openrouter_model"`
	HasOpenRouterAPIKey bool                    `json:"has_openrouter_api_key"`
	LocalBaseURL        string                  `json:"local_base_url"`
	LocalModel          string                  `json:"local_model"`
	WorkspaceRoot       string                  `json:"workspace_root"`
	Workers             map[string]WorkerConfig `json:"workers"`
	CompanionName       string                  `json:"companion_name"`
	Notify              PublicNotify            `json:"notify"`
}

// Default returns sensible defaults (OpenRouter primary, local Ollama/llama.cpp ready).
func Default(workspaceRoot string) Settings {
	provider := ProviderOpenRouter
	if v := os.Getenv("BREEZE_PROVIDER"); v != "" {
		provider = ProviderKind(v)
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
		LocalAPIKey:     "local",
		WorkspaceRoot:   workspaceRoot,
		CompanionName:   "Breeze",
		Notify:          NotifySettings{IncludeDetails: true},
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
		Provider:            s.Provider,
		OpenRouterModel:     s.OpenRouterModel,
		HasOpenRouterAPIKey: s.EffectiveOpenRouterKey() != "",
		LocalBaseURL:        s.LocalBaseURL,
		LocalModel:          s.LocalModel,
		WorkspaceRoot:       s.WorkspaceRoot,
		Workers:             workersCopy,
		CompanionName:       s.CompanionName,
		Notify: PublicNotify{
			NtfyURL:        s.Notify.NtfyURL,
			HasNtfyToken:   s.Notify.NtfyToken != "",
			IncludeDetails: s.Notify.IncludeDetails,
			QuietStart:     s.Notify.QuietStart,
			QuietEnd:       s.Notify.QuietEnd,
		},
	}
}

// Store persists Settings atomically as JSON on disk.
type Store struct {
	mu       sync.RWMutex
	path     string
	settings Settings
}

// OpenStore loads settings from dataDir/settings.json or seeds defaults.
func OpenStore(dataDir, workspaceRoot string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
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
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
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
	return &Store{path: p, settings: s}, nil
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
	fn(&s.settings)
	if err := s.saveLocked(); err != nil {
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
	data, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// TokenFile is the name of the API token file inside the data directory.
const TokenFile = "token"

// LoadOrCreateToken returns the API bearer token stored in dataDir/token,
// creating a random one (0600) on first use. The Tauri shell reads the same file.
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
			// Lost a race with another process (e.g. the Tauri shell); use its token.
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
