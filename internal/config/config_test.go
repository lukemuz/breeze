package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSealedMigrationAndRollback(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(t.TempDir(), "vault")
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", key)
	path := filepath.Join(dir, "settings.json")
	legacy := []byte(`{"provider":"local","local_api_key":"private-local","openrouter_api_key":"private-router","notify":{"ntfy_url":"https://push.example.org/breeze","ntfy_token":"private-ntfy"}}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(dir); err == nil {
		t.Fatal("migrated without a key")
	}
	if raw, _ := os.ReadFile(path); !bytes.Equal(raw, legacy) {
		t.Fatal("lost original on failed migration")
	}
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Notifications once went through ntfy. Its old settings are ignored.
	want := secrets{OpenRouter: "private-router", Local: "private-local"}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("private-")) || !bytes.Contains(raw, []byte("sealed")) {
		t.Fatal("credentials not sealed", err)
	}
	public, _ := json.Marshal(s.Get().Public())
	if bytes.Contains(public, []byte("private-")) {
		t.Fatal("public projection exposed credentials")
	}
	s, err = OpenStore(dir)
	if err != nil || s.Get().secrets() != want {
		t.Fatal("could not reopen", err)
	}
	before := s.Get()
	s.path = filepath.Join(dir, "missing", "settings.json")
	_, err = s.Update(func(v *Settings) {
		v.LocalAPIKey = "other"
		v.Agents["codex"] = AgentConfig{On: true}
		v.Provider = ProviderChatGPT
	})
	if err == nil || !reflect.DeepEqual(before, s.Get()) {
		t.Fatal("failed update did not roll back", err)
	}
	s.path = path
	if err := os.WriteFile(key, bytes.Repeat([]byte{1}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenStore(dir); err == nil {
		t.Fatal("wrong key accepted")
	}
	if _, err = s.Update(func(v *Settings) { v.OpenRouterAPIKey = ""; v.LocalAPIKey = "" }); err != nil {
		t.Fatal(err)
	}
	if next, err := OpenStore(dir); err != nil || next.Get().secrets() != (secrets{}) {
		t.Fatal("clear failed", err)
	}
}

func TestNoKeyNeededForDefaultsAndEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", filepath.Join(dir, "absent"))
	t.Setenv("OPENROUTER_API_KEY", "env-only")
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Update(func(v *Settings) { v.LocalAPIKey = "unavailable" }); err == nil || s.Get().LocalAPIKey != "" {
		t.Fatal("failed keyring update persisted")
	}
	raw, err := os.ReadFile(s.path)
	if err != nil || bytes.Contains(raw, []byte("env-only")) || !s.Get().Public().HasOpenRouterAPIKey {
		t.Fatal("environment fallback")
	}
}

func TestRetiredProviderRequiresSelection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENROUTER_API_KEY", "unused")
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"provider":"mock","companion_name":"Wind"}`), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got.Provider != "" || got.CompanionName != "Wind" {
		t.Fatal("expected preserved settings with no active provider")
	}
}

func TestAgentChoicesFromOlderVersions(t *testing.T) {
	dir := t.TempDir()
	old := `{"provider":"claude","workspace_root":"/x","workers":{"claude":{"enabled":true,"chat":true,"model":"opus"},"codex":{"enabled":true}}}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := OpenStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		if a := s.Get().Agents; a["claude"] != (AgentConfig{On: true, Model: "opus"}) || a["codex"].On {
			t.Fatalf("%+v", a)
		}
		if _, err := s.Update(func(*Settings) {}); err != nil {
			t.Fatal(err)
		}
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "settings.json")); bytes.Contains(raw, []byte("workers")) {
		t.Fatal("old settings remain")
	}
}
