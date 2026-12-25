package server_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/chatgpt"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/server"
	"github.com/lukemuz/luft"
)

type planFixture struct {
	t                      *testing.T
	key                    *rsa.PrivateKey
	nonce, challenge       string
	refresh, calls, revoke atomic.Int32
	invalid                string
	started                chan struct{}
}

func (f *planFixture) idToken() string {
	enc := base64.RawURLEncoding.EncodeToString
	claims := map[string]any{"iss": "https://auth.openai.com", "sub": "one", "aud": "app123", "email": "example@example.test", "exp": time.Now().Unix() + 600, "nonce": f.nonce}
	switch f.invalid {
	case "aud", "iss", "sub", "nonce":
		claims[f.invalid] = "wrong"
	case "exp":
		claims["exp"] = 1
	}
	body, _ := json.Marshal(claims)
	data := enc([]byte(`{"alg":"RS256","kid":"key1"}`)) + "." + enc(body)
	h := sha256.Sum256([]byte(data))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, h[:])
	if f.invalid == "signature" {
		sig[0] ^= 1
	}
	return data + "." + enc(sig)
}

func (f *planFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(media, body string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {media}}, Request: r, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	send := func(v any) (*http.Response, error) {
		b, _ := json.Marshal(v)
		return reply("application/json", string(b))
	}
	enc := base64.RawURLEncoding.EncodeToString
	switch r.URL.String() {
	case "https://auth.openai.com/.well-known/jwks.json":
		return send(map[string]any{"keys": []any{map[string]string{"kid": "key1", "kty": "RSA", "e": "AQAB", "n": enc(f.key.N.Bytes())}}})
	case "https://auth.openai.com/api/accounts/oauth/token":
		if err := r.ParseForm(); err != nil || r.Form.Get("client_id") != "app123" || r.Form.Get("resource") != "https://api.openai.com/v1" || r.Form.Has("client_secret") {
			return nil, fmt.Errorf("bad token request")
		}
		if r.Form.Get("grant_type") == "refresh_token" {
			f.refresh.Add(1)
			if r.Form.Get("refresh_token") != "private-refresh" || r.Form.Has("scope") {
				f.t.Error("bad refresh")
			}
			return send(map[string]any{"access_token": "updated-access", "refresh_token": "changed-refresh", "token_type": "Bearer", "expires_in": 3600})
		}
		verifier := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if enc(verifier[:]) != f.challenge || r.Form.Get("code") != "first-code" || r.Form.Get("redirect_uri") != "http://127.0.0.1:8787/auth/callback" {
			f.t.Error("bad code exchange")
		}
		scope := "openid offline_access resource.invoke chatgpt.tokens.use.direct"
		if f.invalid == "scope" {
			scope = "openid"
		}
		return send(map[string]any{"access_token": "private-access", "refresh_token": "private-refresh", "id_token": f.idToken(), "expires_in": 15, "token_type": "Bearer", "scope": scope})
	case "https://auth.openai.com/.well-known/openid-configuration":
		return send(map[string]string{"issuer": "https://auth.openai.com", "revocation_endpoint": "https://auth.openai.com/api/accounts/oauth/revoke"})
	case "https://auth.openai.com/api/accounts/oauth/revoke":
		if err := r.ParseForm(); err != nil || r.Form.Get("token") != "changed-refresh" || r.Form.Get("token_type_hint") != "refresh_token" || r.Form.Get("client_id") != "app123" {
			f.t.Error("revocation did not use latest refresh token")
		}
		f.revoke.Add(1)
		return reply("text/plain", "")
	case "https://api.openai.com/v1/models":
		return send(map[string]any{"models": []any{map[string]string{"slug": "hidden", "visibility": "hide"}, map[string]string{"slug": "alpha", "visibility": "list", "display_name": "Alpha"}, map[string]string{"slug": "beta", "visibility": "list"}}})
	case "https://api.openai.com/v1/responses":
		if r.Header.Get("Authorization") != "Bearer updated-access" {
			f.t.Error("wrong access token")
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["model"] != "beta" || body["stream"] != true || body["store"] != false || body["instructions"] == nil || body["max_output_tokens"] != nil || body["background"] != nil || body["previous_response_id"] != nil {
			f.t.Error("invalid plan request")
		}
		b, _ := json.Marshal(body)
		if !bytes.Contains(b, []byte(`"type":"namespace"`)) || bytes.Contains(b, []byte("private-access")) {
			f.t.Error("invalid tools or credentials exposed")
		}
		i := f.calls.Add(1)
		funcCall := func(name, args string) any {
			return map[string]any{"type": "function_call", "call_id": "call1", "namespace": "breeze", "name": name, "arguments": args}
		}
		var items []any
		var stream string
		switch i {
		case 1:
			items = []any{map[string]string{"type": "reasoning", "encrypted_content": "encrypted-step"}, funcCall("skill_read", `{"name":"briefing"}`)}
		case 2:
			if !strings.Contains(string(b), "encrypted-step") || !strings.Contains(string(b), "function_call_output") || !strings.Contains(string(b), "Lead with decisions") {
				f.t.Errorf("missing local tool result")
			}
			stream = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"Ready.\"}\n\n"
			items = []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": "Ready."}}}}
		case 3:
			items = []any{funcCall("stay_quiet", `{"note":"Meeting moved.","next":"6h"}`)}
		case 4:
			return &http.Response{StatusCode: 429, Body: http.NoBody}, nil
		case 5:
			close(f.started)
			<-r.Context().Done()
			return nil, r.Context().Err()
		default:
			return nil, fmt.Errorf("unexpected call")
		}
		b, _ = json.Marshal(map[string]any{"type": "response.completed", "response": map[string]any{"status": "completed", "output": items, "usage": map[string]int{"input_tokens": 123, "output_tokens": 7}}})
		return reply("text/event-stream", stream+"data: "+string(b)+"\n\n")
	}
	f.t.Errorf("unexpected request %s", r.URL.Host)
	return nil, fmt.Errorf("not allowed")
}

func TestChatGPTPlan(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &planFixture{key: key, t: t}
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "key")
	if err = os.WriteFile(path, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", path)
	var e *engine.Engine
	var srv *server.Server
	boot := func() {
		var err error
		e, err = engine.New(dir, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		e.ChatGPT = chatgpt.NewWithTransport(dir, f)
		srv, err = server.New(e, server.Options{Token: testToken})
		if err != nil {
			t.Fatal(err)
		}
	}
	boot()
	do := func(path, body string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:5000"
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8787}))
		if strings.HasPrefix(path, "/api/") {
			r.Header.Set("Authorization", "Bearer "+testToken)
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	do("/api/settings", `{"provider":"chatgpt"}`, 200)
	host := ""
	login := func(id string) string {
		t.Helper()
		var result struct{ Authorize string }
		if err := json.Unmarshal([]byte(do("/api/chatgpt", fmt.Sprintf(`{"action":"signin","account":%q,"revision":%q}`, id, e.ChatGPT.State().Revision), 200)), &result); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(result.Authorize)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if u.Host != "auth.openai.com" || q.Get("code_challenge_method") != "S256" || q.Get("state") == "" || q.Get("nonce") == "" || !strings.Contains(q.Get("scope"), "chatgpt.tokens.use.direct") {
			t.Fatal("missing sign-in protections")
		}
		if id == "" && (q.Get("client_id") != "dynamic_agent_client" || q.Get("agent_name_hint") != "Breeze") || id != "" && (q.Get("client_id") != "app123" || q.Has("agent_name_hint")) {
			t.Fatal("registration mismatch")
		}
		if host == "" {
			host = q.Get("ext_agent_host_id")
		}
		if host == "" || host != q.Get("ext_agent_host_id") {
			t.Fatal("host ID changed")
		}
		f.nonce, f.challenge = q.Get("nonce"), q.Get("code_challenge")
		return "/auth/callback?code=first-code&state=" + q.Get("state")
	}
	cb := login("")
	do("/api/chatgpt", `{"action":"cancel"}`, 200)
	do(cb+"&client_id=app123", "", 400)
	for _, bad := range []string{"aud", "iss", "exp", "nonce", "signature", "scope"} {
		f.invalid = bad
		do(login("")+"&client_id=app123", "", 400)
		if e.ChatGPT.State().Active != "" {
			t.Fatal("invalid " + bad + " accepted")
		}
	}
	f.invalid = ""
	cb = login("") + "&client_id=app123"
	do("/auth/callback?state=wrong&code=x", "", 400)
	do(cb, "", 200)
	do(cb, "", 400)
	s := e.ChatGPT.State()
	if s.Active == "" || len(s.Models) != 2 || s.Models[0].Slug != "alpha" || !s.Background {
		t.Fatal(s)
	}
	do("/api/chatgpt", fmt.Sprintf(`{"action":"configure","model":"hidden","revision":%q}`, s.Revision), 400)
	do("/api/chatgpt", fmt.Sprintf(`{"action":"configure","model":"beta","revision":%q}`, s.Revision), 200)
	boot()
	do("/api/chatgpt", fmt.Sprintf(`{"action":"configure","background":false,"revision":%q}`, e.ChatGPT.State().Revision), 200)
	msg, err := e.SendMessage(t.Context(), engine.MainSession, "Brief me")
	if err != nil || msg.Body != "Ready." {
		t.Fatal(msg, err)
	}
	if err = e.Chats.Update(t.Context(), engine.MainSession, func(c *chats.Chat) error {
		c.Follow = &chats.Follow{What: "Meeting update", Again: "6h"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check := func() chats.Check {
		t.Helper()
		if err = e.CheckNow(t.Context(), engine.MainSession); err != nil {
			t.Fatal(err)
		}
		e.Wait()
		return e.Following(t.Context(), engine.MainSession).Log[0]
	}
	if c := check(); !strings.Contains(c.Trouble, "while you are away") || f.calls.Load() != 2 {
		t.Fatal("used the plan without permission", c)
	}
	do("/api/chatgpt", fmt.Sprintf(`{"action":"configure","background":true,"revision":%q}`, e.ChatGPT.State().Revision), 200)
	if c := check(); c.Note != "Meeting moved." || c.Trouble != "" || f.refresh.Load() != 1 {
		t.Fatal(c)
	}
	if c := check(); !strings.Contains(c.Trouble, chatgpt.ErrLimit.Error()) {
		t.Fatal("plan limit should be visible and recoverable", c)
	}
	file, err := os.ReadFile(filepath.Join(dir, "chatgpt.json"))
	if err != nil {
		t.Fatal(err)
	}
	state := do("/api/state", "", 200)
	for _, secret := range []string{"private-access", "updated-access", "private-refresh", "changed-refresh", "encrypted-step", "first-code"} {
		if bytes.Contains(file, []byte(secret)) || strings.Contains(state, secret) {
			t.Fatalf("exposed %s", secret)
		}
	}
	stale, model, err := e.ChatGPT.Provider(true)
	if err != nil {
		t.Fatal(err)
	}
	req := luft.ProviderRequest{Model: model, Messages: []luft.Message{luft.NewUserMessage("Test")}, Tools: []luft.Tool{{Name: "read"}}}
	f.started = make(chan struct{})
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	go func() {
		_, err := stale.Call(ctx, req)
		done <- err
	}()
	select {
	case <-f.started:
	case err := <-done:
		t.Fatalf("request did not start: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	do("/api/chatgpt", fmt.Sprintf(`{"action":"signout","revision":%q}`, e.ChatGPT.State().Revision), 200)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal("sign-out did not interrupt the active response", err)
	}
	if e.ChatGPT.State().Active != "" || f.revoke.Load() != 1 || e.ChatGPT.State().Background {
		t.Fatal("sign-out failed")
	}
	boot()
	if _, err = e.SendMessage(t.Context(), engine.MainSession, "hello"); err == nil {
		t.Fatal("silent fallback")
	}
	f.invalid = "sub"
	do(login(s.Active), "", 400)
	f.invalid = ""
	do(login(s.Active), "", 200)
	if e.ChatGPT.State().Active != s.Active || !e.ChatGPT.State().Background {
		t.Fatal("registration or consent changed")
	}
	if _, err := stale.Call(t.Context(), req); !errors.Is(err, chatgpt.ErrChanged) || f.calls.Load() != 5 {
		t.Fatal("stale job crossed a sign-in boundary", err)
	}
}
