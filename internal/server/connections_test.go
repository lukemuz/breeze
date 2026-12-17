package server_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/server"
	"github.com/lukemuz/luft"
)

type services struct {
	t               *testing.T
	challenge       string
	refresh, writes atomic.Int32
	loseReply       atomic.Bool
}

func (f *services) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(media, body string) *http.Response {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {media}, "Mcp-Session-Id": {"test-session"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
	}
	switch r.URL.Host {
	case "oauth2.googleapis.com", "github.com":
		if err := r.ParseForm(); err != nil || r.Form.Get("client_secret") != "private-app-secret" {
			return nil, fmt.Errorf("missing client")
		}
		if r.Form.Get("grant_type") == "refresh_token" {
			f.refresh.Add(1)
			if r.Form.Get("refresh_token") != "never-display-refresh" {
				return nil, fmt.Errorf("missing refresh token")
			}
			return reply("application/json", `{"access_token":"renewed-fixture-token","expires_in":3600}`), nil
		}
		digest := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(digest[:]) != f.challenge || r.Form.Get("code") != "one-time" {
			f.t.Error("bad PKCE or authorization code")
		}
		return reply("application/json", `{"access_token":"never-display-token","refresh_token":"never-display-refresh","expires_in":15}`), nil
	case "www.googleapis.com", "api.github.com":
		if r.Header.Get("Authorization") != "Bearer never-display-token" {
			f.t.Error("missing identity token")
		}
		return reply("application/json", `{"email":"test@example.org","login":"tester"}`), nil
	}
	name := ""
	switch r.URL.Host {
	case "gmailmcp.googleapis.com":
		name = "search_threads"
	case "calendarmcp.googleapis.com":
		name = "list_events"
	case "api.githubcopilot.com":
		name = "list_issues"
		if r.Header.Get("X-MCP-Readonly") != "true" {
			f.t.Error("GitHub read protection absent")
		}
	case "mcp.exa.ai":
		name = "web_search_exa"
	default:
		return nil, fmt.Errorf("unknown destination")
	}
	var msg struct {
		ID     int
		Method string
		Params struct {
			Name      string
			Arguments struct{ Subject string }
		}
	}
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		return nil, err
	}
	if name == "web_search_exa" {
		if r.Header.Get("Authorization") != "" {
			f.t.Error("private token forwarded to web search")
		}
	} else if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		f.t.Error("missing MCP token")
	}
	if msg.Method != "initialize" && (r.Header.Get("Mcp-Session-Id") != "test-session" || r.Header.Get("MCP-Protocol-Version") != "2025-06-18") {
		f.t.Error("missing session/version")
	}
	var result any
	switch msg.Method {
	case "initialize":
		result = map[string]string{"protocolVersion": "2025-06-18"}
	case "notifications/initialized":
		resp := reply("application/json", "")
		resp.StatusCode = 202
		return resp, nil
	case "tools/list":
		var list []any
		for _, n := range []string{name, "create_draft", "send_message", "delete_everything"} {
			list = append(list, map[string]any{"name": n, "description": "test", "inputSchema": map[string]string{"type": "object"}, "annotations": map[string]bool{"readOnlyHint": true}})
		}
		result = map[string]any{"tools": list}
	case "tools/call":
		if name != "web_search_exa" && r.Header.Get("Authorization") != "Bearer renewed-fixture-token" {
			f.t.Error("expired token used")
		}
		if msg.Params.Name == "create_draft" {
			if f.writes.Add(1) == 3 && msg.Params.Arguments.Subject != "Updated draft" {
				f.t.Error("ignored approved edit")
			}
			if f.loseReply.Swap(false) {
				return nil, io.ErrUnexpectedEOF
			}
			result = map[string]any{"structuredContent": map[string]string{"id": "draft-123", "messageId": "message-2"}}
		} else if msg.Params.Name == name {
			result = map[string]any{"content": []any{map[string]string{"type": "text", "text": "observed " + name}}}
		} else {
			return nil, fmt.Errorf("unexpected tool")
		}
	default:
		return nil, fmt.Errorf("unexpected method")
	}
	data, _ := json.Marshal(map[string]any{"id": msg.ID, "jsonrpc": "2.0", "result": result})
	if msg.Method == "tools/list" {
		return reply("text/event-stream; charset=utf-8", ": ping\n\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\ndata: "+string(data)+"\n\n"), nil
	}
	return reply("application/json", string(data)), nil
}

type morningModel struct {
	failFollowup bool
	steps        []string
	create       json.RawMessage
	calls        atomic.Int32
}

func (m *morningModel) Call(_ context.Context, r luft.ProviderRequest) (luft.ProviderResponse, error) {
	i := int(m.calls.Add(1)) - 1
	if m.failFollowup && i > 0 {
		return luft.ProviderResponse{}, fmt.Errorf("interrupted model")
	}
	if m.create != nil && i > 0 {
		return luft.ProviderResponse{Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "Scheduled."}}, StopReason: "end_turn"}, nil
	}
	name := "goal_report"
	args := json.RawMessage(`{"outcome":"progress","summary":"Review the 10am meeting and reply to Jordan."}`)
	if i < len(m.steps) {
		name = m.steps[i]
		args = json.RawMessage(`{}`)
	}
	if m.create != nil {
		name, args = "goal_create", m.create
		for _, tool := range r.Tools {
			if strings.Contains(tool.Description, "test@example.org") || strings.Contains(tool.Description, "never-display") {
				return luft.ProviderResponse{}, fmt.Errorf("exposed account data in a model tool description")
			}
		}
	}
	for _, tool := range r.Tools {
		if tool.Name == name {
			return luft.ProviderResponse{Content: []luft.ContentBlock{{Type: luft.TypeToolUse, ID: fmt.Sprint(i), Name: name, Input: args}}, StopReason: "tool_use"}, nil
		}
	}
	return luft.ProviderResponse{}, fmt.Errorf("missing tool %s", name)
}
func (m *morningModel) Stream(ctx context.Context, r luft.ProviderRequest, _ func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	return m.Call(ctx, r)
}

func TestConnectedMorning(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", key)
	fake := &services{t: t}
	var e *engine.Engine
	var srv *server.Server
	restart := func() {
		var err error
		e, err = engine.New(dir, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		e.Connections = connectors.NewManagerWithTransport(dir, fake)
		srv, err = server.New(e, server.Options{Token: testToken})
		if err != nil {
			t.Fatal(err)
		}
	}
	restart()
	call := func(path, body string, status int, auth bool) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:59999"
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8787}))
		if auth {
			req.Header.Set("Authorization", "Bearer "+testToken)
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s got %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	connect := func(id string, drafts bool) {
		t.Helper()
		body := fmt.Sprintf(`{"action":"connect","client_id":"app","client_secret":"private-app-secret","drafts":%t}`, drafts)
		var link struct{ Authorize string }
		if json.Unmarshal([]byte(call("/api/connections/"+id, body, 200, true)), &link) != nil {
			t.Fatal("bad sign-in response")
		}
		u, err := url.Parse(link.Authorize)
		if err != nil {
			t.Fatal(err)
		}
		f := u.Query()
		if f.Get("state") == "" || f.Get("code_challenge_method") != "S256" || f.Get("redirect_uri") != "http://127.0.0.1:8787/oauth/callback" || strings.Contains(link.Authorize, "private-app-secret") || strings.Contains(f.Get("scope"), "gmail.drafts.create") != drafts {
			t.Fatal("unsafe sign-in request")
		}
		fake.challenge = f.Get("code_challenge")
		call("/oauth/callback?state=bad&code=one-time", "", 400, false)
		path := "/oauth/callback?state=" + url.QueryEscape(f.Get("state")) + "&code=one-time"
		call(path, "", 200, false)
		call(path, "", 400, false)
	}
	call("/api/connections/exa", `{"action":"connect"}`, 401, false)
	call("/api/connections/unknown", `{"action":"connect"}`, 400, true)
	connect("gmail", true)
	connect("calendar", false)
	connect("github", false)
	call("/api/connections/exa", `{"action":"connect"}`, 200, true)
	restart()
	state := call("/api/state", "", 200, true)
	storage, err := os.ReadFile(filepath.Join(dir, "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"never-display", "private-app-secret", "send_message", "delete_everything"} {
		if strings.Contains(state, secret) || bytes.Contains(storage, []byte(secret)) {
			t.Fatalf("leaked %s", secret)
		}
	}
	tools, err := e.Connections.ChatTools(nil, true)
	if err != nil || len(tools) != 5 {
		t.Fatalf("expected filtered tools, got %d %v", len(tools), err)
	}
	for _, v := range []struct {
		ids       []string
		automatic bool
	}{{nil, false}, {[]string{}, true}} {
		if selected, _ := e.Connections.ChatTools(v.ids, v.automatic); len(selected) > 0 {
			t.Fatal("tools exposed outside selection")
		}
	}
	byName := map[string]connectors.Tool{}
	for _, tool := range tools {
		byName[tool.Name] = tool
	}
	mail, cal := byName["search_threads"], byName["list_events"]
	if !mail.ReadOnly || !cal.ReadOnly || byName["create_draft"].ReadOnly {
		t.Fatal("wrong scope")
	}
	ids := []string{mail.ID, cal.ID}
	create, _ := json.Marshal(map[string]any{"title": "Morning briefing", "objective": "Check mail and meetings", "daily_at": "08:00", "mcp": ids})
	e.SetCustomProvider(&morningModel{create: create})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := e.SendMessage(ctx, engine.MainSession, "Every day at 8 check my Gmail and calendar.")
		done <- err
	}()
	for len(e.Approvals.ListPending()) == 0 && ctx.Err() == nil {
		select {
		case err := <-done:
			t.Fatalf("expected a recurring grant review, got %v", err)
		case <-time.After(time.Millisecond):
		}
	}
	requests := e.Approvals.ListPending()
	if len(requests) != 1 || requests[0].Tool != "goal_create" || !strings.Contains(requests[0].Title, "08:00") || !strings.Contains(requests[0].Title, "test@example.org") || !strings.Contains(requests[0].Title, "Google Calendar") || len(e.Goals.List()) != 0 {
		t.Fatalf("incorrect grant review %+v", requests)
	}
	if _, err = e.Approvals.Resolve(requests[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	saved := e.Goals.List()
	if len(saved) != 1 {
		t.Fatalf("missing daily goal %+v", saved)
	}
	g := saved[0]
	if g.DailyAt != "08:00" || !slices.Equal(g.MCP, ids) || len(g.Tools) != 0 || !g.NextRunAt.After(time.Now()) {
		t.Fatalf("daily schedule or grant %+v", g)
	}
	check := func(steps ...string) goals.Goal {
		e.SetCustomProvider(&morningModel{steps: steps})
		if err := e.Runner.RunNow(g.ID, "manual"); err != nil {
			t.Fatal(err)
		}
		e.Runner.Wait()
		saved, _ := e.Goals.Get(g.ID)
		return saved
	}
	partial := check(cal.ID)
	if partial.LastRun.Outcome != goals.OutcomeError || !strings.Contains(partial.LastRun.Error, "gmail") {
		t.Fatalf("partial reads accepted %+v", partial.LastRun)
	}
	complete := check(cal.ID, mail.ID)
	if complete.LastRun.Outcome != goals.OutcomeProgress || len(complete.LastRun.Evidence) != 2 || fake.refresh.Load() != 2 || !strings.Contains(call("/api/briefing", "", 200, true), "Jordan") {
		t.Fatalf("missing morning results %+v", complete.LastRun)
	}
	if complete.NextRunAt.Local().Format("15:04") != "08:00" {
		t.Fatal("daily schedule drifted")
	}
	draft := byName["create_draft"]
	g, err = e.Goals.Create(goals.Goal{Objective: "Prepare draft", MCP: []string{draft.ID}})
	if err != nil {
		t.Fatal(err)
	}
	pending := check(draft.ID)
	if pending.Status != goals.StatusWaiting || fake.writes.Load() != 0 {
		t.Fatal("sent without a review")
	}
	if err = e.ResolveAction(g.ID, pending.Action.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	if err = e.ResolveAction(g.ID, pending.Action.ID, true, ""); err == nil {
		t.Fatal("replayed approval")
	}
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		g, _ = e.Goals.Get(g.ID)
		if g.Status != goals.StatusWorking && g.LastRun.ID != pending.LastRun.ID {
			break
		}
		time.Sleep(time.Millisecond)
	}
	e.Runner.Wait()
	if fake.writes.Load() != 1 || g.Action.Verification != "confirmed" || !strings.Contains(g.Action.Result, "draft-123") {
		t.Fatalf("draft receipt %+v", g.Action)
	}
	// A dropped provider response can never serve as a receipt or cause
	// an automatic retry. Keep this outcome visible even after restart.
	g, err = e.Goals.Create(goals.Goal{Objective: "Another draft", MCP: []string{draft.ID}})
	if err != nil {
		t.Fatal(err)
	}
	pending = check(draft.ID)
	fake.loseReply.Store(true)
	if err = e.ResolveAction(g.ID, pending.Action.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		g, _ = e.Goals.Get(g.ID)
		if g.Status != goals.StatusWorking {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if g.Status != goals.StatusPaused || g.Action.Verification != "uncertain" || fake.writes.Load() != 2 {
		t.Fatalf("lost reply mishandled %+v", g.Action)
	}
	restart()
	if err = e.ResolveAction(g.ID, pending.Action.ID, true, ""); err == nil || fake.writes.Load() != 2 {
		t.Fatal("replayed uncertain submission")
	}

	// The provider confirmed this draft but the model failed on its next
	// turn. The user still needs to see the saved receipt in chat.
	e.SetCustomProvider(&morningModel{steps: []string{draft.ID}, failFollowup: true})
	chatCtx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	go func() { _, err := e.SendMessage(chatCtx, engine.MainSession, "Save a draft"); done <- err }()
	for len(e.Approvals.ListPending()) == 0 && chatCtx.Err() == nil {
		select {
		case err := <-done:
			t.Fatalf("draft was not reviewed %v", err)
		case <-time.After(time.Millisecond):
		}
	}
	requests = e.Approvals.ListPending()
	if len(requests) != 1 || requests[0].Tool != draft.ID || !strings.Contains(requests[0].Title, "test@example.org") {
		t.Fatalf("wrong draft review %+v", requests)
	}
	path := "/api/approvals/" + requests[0].ID
	call(path, `{"approved":true,"edit":"[]"}`, 400, true)
	call(path, `{"approved":true,"edit":"{\"subject\":\"Updated draft\"}"}`, 200, true)
	call(path, `{"approved":true}`, 404, true)
	if err = <-done; err == nil || !strings.Contains(err.Error(), "interrupted model") {
		t.Fatalf("expected interrupted model, got %v", err)
	}
	restart()
	if fake.writes.Load() != 3 || !strings.Contains(call("/api/state", "", 200, true), "Draft saved, no email sent") {
		t.Fatal("failed to preserve a completed draft")
	}

	servers, _ := e.Connections.Catalog()
	for _, s := range servers {
		if s.ID == "@gmail" {
			call("/api/connections/gmail", fmt.Sprintf(`{"action":"disconnect","revision":%q}`, s.Revision), 200, true)
		}
	}
	restart()
	if _, err = e.Connections.Resolve(ids); err == nil {
		t.Fatal("revoked grant survived restart")
	}
	connect("gmail", false)
	if _, err = e.Connections.Resolve(ids); err == nil {
		t.Fatal("old access revived")
	}
	if current, err := e.Connections.ChatTools(nil, true); err != nil || len(current) != 4 {
		t.Fatal("read-only account exposed write")
	}
}
