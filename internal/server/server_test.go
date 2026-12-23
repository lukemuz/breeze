package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/server"
	"github.com/lukemuz/luft"
)

const testToken = "test-token-123"

type env struct {
	eng       *engine.Engine
	ts        *httptest.Server
	workspace string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	ws := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(filepath.Join(ws, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	eng, err := engine.New(filepath.Join(dir, "data"), ws)
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	if _, err := eng.Settings.Update(func(s *config.Settings) { s.Provider = config.ProviderMock }); err != nil {
		t.Fatal(err)
	}
	eng.Workers.SetRunner(
		func(_ context.Context, binary string, args []string, _ string, onLine func(string)) (string, error) {
			if onLine != nil {
				onLine(`{"type":"progress","text":"working on task"}`)
			}
			return "fake " + binary + " output (" + strings.Join(args, " ") + ")", nil
		},
		func(bin string) (string, error) { return "/usr/local/bin/" + bin, nil },
	)
	srv, err := server.New(eng, server.Options{Token: testToken})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(func() {
		ts.Close()
		eng.Runner.Wait()
	})
	return &env{eng: eng, ts: ts, workspace: ws}
}

func (e *env) do(t *testing.T, method, path string, body any, hdr ...string) *http.Response {
	t.Helper()
	var r bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&r).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, e.ts.URL+path, &r)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+testToken)
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i+1] == "" {
			req.Header.Del(hdr[i])
		} else {
			req.Header.Set(hdr[i], hdr[i+1])
		}
	}
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func (e *env) state(t *testing.T) server.StateResponse {
	t.Helper()
	var st server.StateResponse
	resp := e.do(t, http.MethodGet, "/api/state", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("state: %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestNewRequiresToken(t *testing.T) {
	eng, err := engine.New(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.New(eng, server.Options{}); err == nil {
		t.Fatal("expected error for empty token")
	}
}

func TestAuthIsAlwaysRequired(t *testing.T) {
	e := newEnv(t)
	if resp := e.do(t, http.MethodGet, "/api/state", nil, "Authorization", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: expected 401, got %d", resp.StatusCode)
	}
	if resp := e.do(t, http.MethodGet, "/api/state", nil, "Authorization", "Bearer wrong"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token: expected 401, got %d", resp.StatusCode)
	}
	// Query-string tokens are accepted only for the WebSocket endpoint.
	if resp := e.do(t, http.MethodGet, "/api/state?token="+testToken, nil, "Authorization", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("query token on /api/state: expected 401, got %d", resp.StatusCode)
	}
	if resp := e.do(t, http.MethodGet, "/api/health", nil, "Authorization", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("health: expected 200, got %d", resp.StatusCode)
	}
	// A cross-site "simple" POST without the token cannot start a worker.
	if resp := e.do(t, http.MethodPost, "/api/workers/run", map[string]string{"worker": "claude", "prompt": "x"},
		"Authorization", "", "Content-Type", "text/plain", "Origin", "https://evil.example"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("CSRF worker run: expected 401, got %d", resp.StatusCode)
	}
}

func TestCORSAllowlist(t *testing.T) {
	e := newEnv(t)
	cases := map[string]bool{
		"https://evil.example":  false,
		"tauri://localhost":     false,
		"http://localhost:5173": true,
		e.ts.URL:                true, // same-origin
		"http://127.0.0.1:1":    false,
	}
	spoofed := e.do(t, http.MethodOptions, "/api/state", nil, "Origin", "https://evil.example", "X-Forwarded-Host", "evil.example")
	if spoofed.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("trusted forwarded host")
	}
	for origin, allowed := range cases {
		resp := e.do(t, http.MethodOptions, "/api/state", nil, "Origin", origin)
		got := resp.Header.Get("Access-Control-Allow-Origin")
		if allowed && got != origin {
			t.Errorf("origin %s: expected ACAO echo, got %q", origin, got)
		}
		if !allowed && got != "" {
			t.Errorf("origin %s: expected no ACAO, got %q", origin, got)
		}
		if got == "*" {
			t.Errorf("wildcard CORS must never be sent")
		}
	}
}

func wsHandshake(t *testing.T, ts *httptest.Server, path, origin string) (string, *bufio.Reader, net.Conn) {
	t.Helper()
	addr := strings.TrimPrefix(ts.URL, "http://")
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	req := "GET " + path + " HTTP/1.1\r\nHost: " + addr + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n"
	if origin != "" {
		req += "Origin: " + origin + "\r\n"
	}
	req += "\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	status, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return status, br, conn
}

func TestWebSocketAuthAndOrigin(t *testing.T) {
	e := newEnv(t)

	status, _, conn := wsHandshake(t, e.ts, "/api/events", "")
	conn.Close()
	if !strings.Contains(status, "401") {
		t.Fatalf("no token: expected 401, got %q", status)
	}

	status, _, conn = wsHandshake(t, e.ts, "/api/events?token="+testToken, "https://evil.example")
	conn.Close()
	if !strings.Contains(status, "403") {
		t.Fatalf("foreign origin: expected 403, got %q", status)
	}

	status, br, conn := wsHandshake(t, e.ts, "/api/events?token="+testToken, "http://localhost:5173")
	defer conn.Close()
	if !strings.Contains(status, "101") {
		t.Fatalf("expected 101, got %q", status)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	hdr := make([]byte, 2)
	if _, err := br.Read(hdr); err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, int(hdr[1]&0x7F))
	if _, err := br.Read(payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"type":"connected"`) {
		t.Fatalf("expected connected event, got %s", payload)
	}
}

func TestChatRemembersAndSettingsRedact(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", key)
	e := newEnv(t)
	resp := e.do(t, http.MethodPost, "/api/chat", map[string]any{"message": "remember check flights next Tuesday", "sync": true})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("chat: %d", resp.StatusCode)
	}
	st := e.state(t)
	if len(st.Messages) < 2 {
		t.Fatalf("expected >= 2 messages, got %d", len(st.Messages))
	}
	found := false
	for _, d := range st.Memory {
		if d.Key == "profile" && strings.Contains(d.Content, "check flights next Tuesday") {
			found = true
		}
	}
	if !found {
		t.Fatalf("profile.md not updated: %+v", st.Memory)
	}

	resp = e.do(t, http.MethodPost, "/api/settings", map[string]any{
		"openrouter_api_key": "sk-or-secret-test",
		"local_api_key":      "private-local",
		"notify":             map[string]any{"ntfy_url": "https://push.example.org/abc", "ntfy_token": "secret-ntfy"},
		"workspace_root":     filepath.Join(e.workspace, "sub"),
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settings: %d", resp.StatusCode)
	}
	raw, _ := json.Marshal(e.state(t).Settings)
	if strings.Contains(string(raw), "private-local") || strings.Contains(string(raw), "sk-or-secret-test") || strings.Contains(string(raw), "secret-ntfy") {
		t.Fatalf("secrets leaked in public settings: %s", raw)
	}
	st = e.state(t)
	if !st.Settings.HasLocalAPIKey || !st.Settings.HasOpenRouterAPIKey || !st.Settings.Notify.HasNtfyToken || st.Settings.WorkspaceRoot != filepath.Join(e.workspace, "sub") {
		t.Fatalf("unexpected settings: %+v", st.Settings)
	}
	if resp := e.do(t, http.MethodPost, "/api/settings", map[string]any{"workspace_root": "/definitely/not/here"}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad workspace: expected 400, got %d", resp.StatusCode)
	}
	if resp := e.do(t, http.MethodPost, "/api/settings", map[string]any{"clear_openrouter_api_key": true}); resp.StatusCode != http.StatusOK {
		t.Fatalf("clear key: %d", resp.StatusCode)
	}
	t.Setenv("OPENROUTER_API_KEY", "")
	if e.state(t).Settings.HasOpenRouterAPIKey {
		t.Fatalf("expected key cleared")
	}
}

func TestChatFailureKeepsNothingAndReportsError(t *testing.T) {
	e := newEnv(t)
	t.Setenv("OPENROUTER_API_KEY", "")
	_, _ = e.eng.Settings.Update(func(s *config.Settings) { s.Provider = config.ProviderOpenRouter; s.OpenRouterAPIKey = "" })
	resp := e.do(t, http.MethodPost, "/api/chat", map[string]any{"message": "hello", "sync": true})
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.OK || !strings.Contains(out.Error, "no model configured") {
		t.Fatalf("expected configuration error, got %+v", out)
	}
	if n := len(e.state(t).Messages); n != 0 {
		t.Fatalf("message should not be saved when no model is configured, got %d messages", n)
	}
}

func TestDelegationRequiresApproval(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodPost, "/api/chat", map[string]any{"message": "ask claude to summarize this repo"})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", resp.StatusCode)
	}
	var pendingID string
	waitFor(t, "approval card", func() bool {
		if p := e.eng.Approvals.ListPending(); len(p) > 0 {
			pendingID = p[0].ID
			if p[0].Tool != "delegate_claude" {
				t.Fatalf("expected delegate_claude, got %s", p[0].Tool)
			}
			return true
		}
		return false
	})
	if resp := e.do(t, http.MethodPost, "/api/approvals/"+pendingID, map[string]any{"approved": true}); resp.StatusCode != http.StatusOK {
		t.Fatalf("approve: %d", resp.StatusCode)
	}
	waitFor(t, "job done", func() bool {
		jobs := e.eng.Workers.ListJobs()
		return len(jobs) > 0 && jobs[0].Status == "done"
	})
	waitFor(t, "job report in inbox and chat", func() bool {
		st := e.state(t)
		inInbox := false
		for _, it := range st.Inbox {
			if it.Kind == "job" {
				inInbox = true
			}
		}
		inChat := false
		for _, m := range st.Messages {
			if strings.Contains(m.Body, "Background job report") {
				inChat = true
			}
		}
		return inInbox && inChat && !st.ChatBusy
	})
}

func TestWorkerRunGating(t *testing.T) {
	e := newEnv(t)
	_, _ = e.eng.Settings.Update(func(s *config.Settings) {
		w := s.Workers["codex"]
		w.Enabled = false
		s.Workers["codex"] = w
	})
	if resp := e.do(t, http.MethodPost, "/api/workers/run", map[string]any{"worker": "codex", "prompt": "hi"}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("disabled worker: expected 400, got %d", resp.StatusCode)
	}
	if resp := e.do(t, http.MethodPost, "/api/workers/run", map[string]any{"worker": "claude", "prompt": "hi", "work_dir": "/etc"}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("outside workspace: expected 400, got %d", resp.StatusCode)
	}
	if resp := e.do(t, http.MethodPost, "/api/workers/run", map[string]any{"worker": "claude", "prompt": "hi", "work_dir": "../.."}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal: expected 400, got %d", resp.StatusCode)
	}
	if resp := e.do(t, http.MethodPost, "/api/workers/run", map[string]any{"worker": "claude", "prompt": "hi", "work_dir": "sub"}); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("valid run: expected 202, got %d", resp.StatusCode)
	}
	waitFor(t, "job done", func() bool {
		jobs := e.eng.Workers.ListJobs()
		return len(jobs) == 1 && jobs[0].Status == "done" && strings.HasSuffix(jobs[0].WorkDir, "sub")
	})
}

func TestArtifactsAreNotServedRawAndDataPersists(t *testing.T) {
	e := newEnv(t)
	st := e.state(t)
	if len(st.Artifacts) < 2 {
		t.Fatalf("expected starter artifacts, got %d", len(st.Artifacts))
	}
	resp, err := e.ts.Client().Get(e.ts.URL + "/artifacts/focus-board.html")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("artifact HTML must not be served unauthenticated as a page")
	}

	if resp := e.do(t, http.MethodPut, "/api/artifacts/focus-board/data", map[string]any{"tasks": []map[string]any{{"id": "1", "text": "Book cabin"}}}); resp.StatusCode != http.StatusOK {
		t.Fatalf("put data: %d", resp.StatusCode)
	}
	resp = e.do(t, http.MethodGet, "/api/artifacts/focus-board/data", nil)
	var data map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&data)
	if _, ok := data["tasks"]; !ok {
		t.Fatalf("data not persisted: %+v", data)
	}
	if resp := e.do(t, http.MethodPost, "/api/artifacts", map[string]any{"slug": "trip", "title": "Trip", "html": "<p>x</p>"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("create: %d", resp.StatusCode)
	}
	if resp := e.do(t, http.MethodDelete, "/api/artifacts/trip", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if resp := e.do(t, http.MethodGet, "/api/artifacts/..%2fsettings", nil); resp.StatusCode == http.StatusOK {
		t.Fatalf("path traversal slug must fail")
	}
}

// scriptedGoalProvider answers goal runs with queued reports.
type scriptedGoalProvider struct {
	mu      sync.Mutex
	reports []map[string]string
}

func (p *scriptedGoalProvider) Call(ctx context.Context, req luft.ProviderRequest) (luft.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.reports) == 0 {
		return luft.ProviderResponse{Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "nothing"}}, StopReason: "end_turn"}, nil
	}
	r := p.reports[0]
	p.reports = p.reports[1:]
	in, _ := json.Marshal(r)
	return luft.ProviderResponse{
		Content:    []luft.ContentBlock{{Type: luft.TypeToolUse, ID: "c1", Name: "goal_report", Input: in}},
		StopReason: "tool_use",
	}, nil
}

func (p *scriptedGoalProvider) Stream(ctx context.Context, req luft.ProviderRequest, _ func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	return p.Call(ctx, req)
}

func TestGoalLifecycleOverAPI(t *testing.T) {
	e := newEnv(t)
	prov := &scriptedGoalProvider{reports: []map[string]string{
		{"outcome": "progress", "summary": "Tauri v3 is not out yet; latest is 2.9.", "notes_append": "latest seen: 2.9"},
		{"outcome": "progress", "summary": "Tauri v3 is not out yet; latest is 2.9."}, // duplicate: not surfaced again
		{"outcome": "needs_user", "summary": "A v3 beta exists.", "question": "Should betas count?"},
		{"outcome": "done", "summary": "Tauri v3.0.0 shipped today."},
	}}
	e.eng.SetCustomProvider(prov)

	resp := e.do(t, http.MethodPost, "/api/goals", map[string]any{"title": "Tauri v3", "objective": "Tell me when Tauri v3 ships", "check_every": "6h"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create goal: %d", resp.StatusCode)
	}
	var created struct {
		Goal server.GoalView `json:"goal"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&created)
	id := created.Goal.ID
	if created.Goal.MinInterval.D() != 6*time.Hour {
		t.Fatalf("expected 6h interval, got %v", created.Goal.MinInterval.D())
	}

	countGoalItems := func() int {
		n := 0
		for _, it := range e.state(t).Inbox {
			if it.GoalID == id {
				n++
			}
		}
		return n
	}
	lastOutcome := func() goals.Outcome {
		g, _ := e.eng.Goals.Get(id)
		if g.LastRun == nil {
			return ""
		}
		return g.LastRun.Outcome
	}

	waitFor(t, "first run", func() bool { e.eng.Runner.Wait(); return lastOutcome() == goals.OutcomeProgress })
	if n := countGoalItems(); n != 1 {
		t.Fatalf("expected 1 surfaced item, got %d", n)
	}
	notes, _ := e.eng.Goals.Notes(id)
	if !strings.Contains(notes, "latest seen: 2.9") {
		t.Fatalf("notes not appended: %q", notes)
	}

	if resp := e.do(t, http.MethodPost, "/api/goals/"+id+"/run", nil); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("run now: %d", resp.StatusCode)
	}
	e.eng.Runner.Wait()
	if n := countGoalItems(); n != 1 {
		t.Fatalf("duplicate summary should not surface again, got %d items", n)
	}

	_ = e.do(t, http.MethodPost, "/api/goals/"+id+"/run", nil)
	e.eng.Runner.Wait()
	g, _ := e.eng.Goals.Get(id)
	if g.Status != goals.StatusNeedsUser || g.Question != "Should betas count?" {
		t.Fatalf("expected needs_user with question, got %s %q", g.Status, g.Question)
	}

	if resp := e.do(t, http.MethodPost, "/api/goals/"+id+"/answer", map[string]string{"answer": "No, only stable."}); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("answer: %d", resp.StatusCode)
	}
	e.eng.Runner.Wait()
	g, _ = e.eng.Goals.Get(id)
	if g.Status != goals.StatusDone {
		t.Fatalf("expected done, got %s", g.Status)
	}
	notes, _ = e.eng.Goals.Notes(id)
	if !strings.Contains(notes, "No, only stable.") {
		t.Fatalf("answer not recorded in notes: %q", notes)
	}
	if resp := e.do(t, http.MethodPost, "/api/goals/"+id+"/run", nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("running a done goal should fail, got %d", resp.StatusCode)
	}

	resp = e.do(t, http.MethodGet, "/api/goals/"+id, nil)
	var detail struct {
		Runs []goals.RunRecord `json:"runs"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&detail)
	if len(detail.Runs) != 4 || detail.Runs[0].Outcome != goals.OutcomeDone {
		t.Fatalf("expected 4 runs newest first, got %+v", detail.Runs)
	}

	if resp := e.do(t, http.MethodDelete, "/api/goals/"+id, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if n := countGoalItems(); n != 0 {
		t.Fatalf("deleting a goal should hide its inbox items, got %d", n)
	}
}

func TestGoalWithoutModelErrorsInsteadOfStayingQuiet(t *testing.T) {
	e := newEnv(t)
	t.Setenv("OPENROUTER_API_KEY", "")
	_, _ = e.eng.Settings.Update(func(s *config.Settings) { s.Provider = config.ProviderOpenRouter; s.OpenRouterAPIKey = "" })
	g, err := e.eng.Goals.Create(goals.Goal{Title: "x", Objective: "watch something"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < goals.FailAfterErrors; i++ {
		if err := e.eng.Runner.RunNow(g.ID, "manual"); err != nil && i == 0 {
			t.Fatal(err)
		}
		e.eng.Runner.Wait()
	}
	got, _ := e.eng.Goals.Get(g.ID)
	if got.LastRun == nil || got.LastRun.Outcome != goals.OutcomeError || !strings.Contains(got.LastRun.Error, "no model configured") {
		t.Fatalf("expected configuration error, got %+v", got.LastRun)
	}
	if got.Status != goals.StatusFailed {
		t.Fatalf("expected failed after %d errors, got %s", goals.FailAfterErrors, got.Status)
	}
	stopped := false
	for _, it := range e.state(t).Inbox {
		if it.GoalID == g.ID && strings.Contains(it.Title, "stopped") {
			stopped = true
		}
	}
	if !stopped {
		t.Fatalf("expected a 'stopped' card in Today")
	}
}

func TestDemoModeCreatesGoalFromChat(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodPost, "/api/chat", map[string]any{"message": "watch the Tauri changelog for v3", "sync": true})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("chat: %d", resp.StatusCode)
	}
	st := e.state(t)
	if len(st.Goals) != 1 || st.Goals[0].CreatedBy != "assistant" {
		t.Fatalf("expected one assistant-created goal, got %+v", st.Goals)
	}
	// Demo goal runs file a report without any API key.
	if err := e.eng.Runner.RunNow(st.Goals[0].ID, "manual"); err != nil {
		t.Fatal(err)
	}
	e.eng.Runner.Wait()
	g, _ := e.eng.Goals.Get(st.Goals[0].ID)
	if g.LastRun == nil || g.LastRun.Outcome != goals.OutcomeProgress {
		t.Fatalf("expected demo progress run, got %+v", g.LastRun)
	}
}

func TestNotifyTestEndpoint(t *testing.T) {
	e := newEnv(t)
	for _, topic := range []string{"https://ntfy.sh/topic", " http://NTFY.SH.:80/topic ", "https://sub.ntfy.sh/topic"} {
		resp := e.do(t, http.MethodPost, "/api/settings", map[string]any{
			"notify": map[string]any{"ntfy_url": topic, "ntfy_token": "secret", "quiet_start": "22:00"},
		})
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("public topic %q: expected 400, got %d", topic, resp.StatusCode)
		}
		if n := e.eng.Settings.Get().Notify; n.NtfyURL != "" || n.NtfyToken != "" || n.QuietStart != "" {
			t.Fatal("rejected patch changed notification settings")
		}
	}
	if resp := e.do(t, http.MethodPost, "/api/notify/test", nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unconfigured notify test: expected 400, got %d", resp.StatusCode)
	}
	var hits int
	var mu sync.Mutex
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
	}))
	defer ntfy.Close()
	_ = e.do(t, http.MethodPost, "/api/settings", map[string]any{"notify": map[string]any{"ntfy_url": ntfy.URL + "/topic"}})
	if resp := e.do(t, http.MethodPost, "/api/notify/test", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("notify test: %d", resp.StatusCode)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits != 1 {
		t.Fatalf("expected 1 ntfy hit, got %d", hits)
	}
}

func TestWorkerTimeoutSetting(t *testing.T) {
	e := newEnv(t)
	findClaude := func() int {
		for _, w := range e.state(t).Workers {
			if w.ID == "claude" {
				return w.TimeoutMinutes
			}
		}
		return -1
	}
	if got := findClaude(); got != 30 {
		t.Fatalf("default timeout: expected 30 minutes, got %d", got)
	}
	if resp := e.do(t, http.MethodPost, "/api/settings", map[string]any{"toggle_worker": map[string]any{"id": "claude", "timeout_minutes": 90}}); resp.StatusCode != http.StatusOK {
		t.Fatalf("set timeout: %d", resp.StatusCode)
	}
	if got := findClaude(); got != 90 {
		t.Fatalf("expected 90 minutes, got %d", got)
	}
	for _, bad := range []int{0, 241} {
		if resp := e.do(t, http.MethodPost, "/api/settings", map[string]any{"toggle_worker": map[string]any{"id": "claude", "timeout_minutes": bad}}); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("timeout %d: expected 400, got %d", bad, resp.StatusCode)
		}
	}
}

func TestArchiveAPI(t *testing.T) {
	e := newEnv(t)
	post := func(path string, body any) {
		t.Helper()
		if r := e.do(t, "POST", path, body); r.StatusCode != 200 {
			t.Fatal(path, r.StatusCode)
		}
	}
	post("/api/chat", map[string]any{"message": "test archive needle", "sync": true})
	if r := e.do(t, "DELETE", "/api/chat/threads/main", nil); r.StatusCode != 200 {
		t.Fatal("archive", r.StatusCode)
	}
	path := "/api/chat/archives"
	var archives []engine.Archive
	if err := json.NewDecoder(e.do(t, "GET", path+"?q=NEEDLE", nil).Body).Decode(&archives); err != nil || len(archives) != 1 {
		t.Fatal(err, archives)
	}
	id := archives[0].ID
	var msgs []engine.ChatMessage
	if err := json.NewDecoder(e.do(t, "GET", path+"/"+id, nil).Body).Decode(&msgs); err != nil || len(msgs) == 0 || msgs[0].Body != "test archive needle" {
		t.Fatal(err, msgs)
	}
	if r := e.do(t, "GET", path+"/main", nil); r.StatusCode != 404 {
		t.Fatal("read non-archive")
	}
	post(path+"/"+id+"/restore", nil)
	if r := e.do(t, "GET", path+"/"+id, nil); r.StatusCode != 404 {
		t.Fatal("still archived")
	}
}
