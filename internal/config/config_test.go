package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLegacyPublicTopicDisabled(t *testing.T) {
	for _, format := range []string{"plaintext", "sealed"} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			key := filepath.Join(t.TempDir(), "vault")
			t.Setenv("BREEZE_CONNECTION_KEY_FILE", key)
			if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "settings.json")
			old := Default(dir)
			old.LocalAPIKey = "keep"
			old.Notify = NotifySettings{NtfyURL: "https://NTFY.SH.:443/old-topic", NtfyToken: "old-token", QuietStart: "22:00", AppURL: "https://breeze.example.org"}
			if format == "sealed" {
				// Simulate an older writer, before validation on Update.
				st := Store{path: path, settings: old}
				if err := st.saveLocked(); err != nil {
					t.Fatal(err)
				}
			} else {
				raw, err := json.Marshal(old)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			st, err := OpenStore(dir, dir)
			if err != nil {
				t.Fatal(err)
			}
			s := st.Get()
			want := old.Notify
			want.NtfyURL, want.NtfyToken = "", ""
			if s.Notify != want || s.LocalAPIKey != "keep" || s.Public().Notify.HasNtfyToken || s.Public().Notify.NtfyURL != "" {
				t.Fatal("legacy topic still enabled or unrelated settings changed")
			}
			if _, err := st.Update(func(s *Settings) { s.CompanionName = "Test" }); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil || bytes.Contains(raw, []byte("old-topic")) {
				t.Fatal("legacy topic persisted after save", err)
			}
			st, err = OpenStore(dir, dir)
			if err != nil || st.Get().Notify != want || st.Get().LocalAPIKey != "keep" {
				t.Fatal("unexpected settings after reopen", err)
			}
		})
	}
}

func TestUnknownLegacyTopicIsInactiveButPreserved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"notify":{"ntfy_url":"topic-only"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.Update(func(s *Settings) { s.CompanionName = "Test" })
	if err != nil || s.Notify.NtfyURL != "topic-only" || s.Public().Notify.NtfyURL != "" {
		t.Fatal("unexpected legacy topic handling", err)
	}
}

func TestSealedMigrationAndRollback(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(t.TempDir(), "vault")
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", key)
	path := filepath.Join(dir, "settings.json")
	legacy := []byte(`{"provider":"local","local_api_key":"private-local","openrouter_api_key":"private-router","notify":{"ntfy_url":"https://push.example.org/breeze","ntfy_token":"private-ntfy"}}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(dir, ""); err == nil {
		t.Fatal("migrated without a key")
	}
	if raw, _ := os.ReadFile(path); !bytes.Equal(raw, legacy) {
		t.Fatal("lost original on failed migration")
	}
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	want := secrets{OpenRouter: "private-router", Local: "private-local", Ntfy: "private-ntfy"}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("private-")) || !bytes.Contains(raw, []byte("sealed")) {
		t.Fatal("credentials not sealed", err)
	}
	public, _ := json.Marshal(s.Get().Public())
	if bytes.Contains(public, []byte("private-")) {
		t.Fatal("public projection exposed credentials")
	}
	s, err = OpenStore(dir, "")
	if err != nil || s.Get().secrets() != want || s.Get().Notify.NtfyURL != "https://push.example.org/breeze" {
		t.Fatal("could not reopen", err)
	}
	before := s.Get()
	s.path = filepath.Join(dir, "missing", "settings.json")
	_, err = s.Update(func(v *Settings) { v.Notify.NtfyToken = "other"; delete(v.Workers, "codex"); v.Provider = ProviderMock })
	if err == nil || !reflect.DeepEqual(before, s.Get()) {
		t.Fatal("failed update did not roll back", err)
	}
	s.path = path
	if err := os.WriteFile(key, bytes.Repeat([]byte{1}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenStore(dir, ""); err == nil {
		t.Fatal("wrong key accepted")
	}
	if _, err = s.Update(func(v *Settings) { v.OpenRouterAPIKey = ""; v.LocalAPIKey = ""; v.Notify.NtfyToken = "" }); err != nil {
		t.Fatal(err)
	}
	if next, err := OpenStore(dir, ""); err != nil || next.Get().secrets() != (secrets{}) {
		t.Fatal("clear failed", err)
	}
}

func TestNoKeyNeededForDefaultsAndEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", filepath.Join(dir, "absent"))
	t.Setenv("OPENROUTER_API_KEY", "env-only")
	s, err := OpenStore(dir, "")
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
