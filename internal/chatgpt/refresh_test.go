package chatgpt

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type refreshTransport func(*http.Request) (*http.Response, error)

func (f refreshTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRefreshRotatesOnceForConcurrentTurns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", path)
	var hits atomic.Int32
	rt := refreshTransport(func(r *http.Request) (*http.Response, error) {
		hits.Add(1)
		if r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != "old-refresh" || r.FormValue("client_id") != "app" {
			t.Error("wrong refresh request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"access_token":"new-access","refresh_token":"rotated-refresh","expires_in":3600,"token_type":"Bearer"}`))}, nil
	})
	m := NewWithTransport(dir, rt)
	db := record{Vault: "test", Host: "device", Active: "user", Revision: "r", Model: "mock", Models: []Model{{Slug: "mock"}}, Registrations: []registration{{Account: Account{ID: "user"}, Client: "app"}}}
	if err := db.seal(t.Context(), credentials{Scope: permission, Access: "expired", Refresh: "old-refresh", Expiry: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := m.save(db); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, model, err := m.Provider(false)
			if err != nil {
				t.Error(err)
				return
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			token, release, err := p.start(ctx, model, cancel)
			if err != nil {
				t.Error(err)
				return
			}
			defer release()
			if token != "new-access" {
				t.Error("stale token")
			}
		}()
	}
	wg.Wait()
	saved, err := NewWithTransport(dir, rt).load()
	if err != nil {
		t.Fatal(err)
	}
	c, err := saved.open(t.Context())
	if err != nil || c.Refresh != "rotated-refresh" || c.Scope != permission || hits.Load() != 1 {
		t.Fatalf("rotation failed with %d calls: %v", hits.Load(), err)
	}
}

func TestProviderForUsesOnlyListedModels(t *testing.T) {
	m := New(t.TempDir())
	db := record{Vault: "test", Host: "device", Active: "user", Revision: "r", Model: "a", Models: []Model{{Slug: "a"}, {Slug: "b"}}}
	if err := m.save(db); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{"": "a", "a": "a", "b": "b"} {
		if _, got, err := m.ProviderFor(in, false); err != nil || got != want {
			t.Errorf("%q = %q, %v", in, got, err)
		}
	}
	if _, _, err := m.ProviderFor("gone", false); err == nil || m.Supports("gone") {
		t.Error("used an unlisted model")
	}
	if _, _, err := m.ProviderFor("b", true); err != ErrBackground {
		t.Error("background access must stay separate", err)
	}
}
