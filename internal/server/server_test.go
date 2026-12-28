package server_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/agents/agentstest"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/breeze/internal/server"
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
	eng, err := engine.New(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	eng.SetCustomProvider(&morningModel{})
	srv, err := server.New(eng, server.Options{Token: testToken})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(func() {
		ts.Close()
		eng.Wait()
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
	eng, err := engine.New(t.TempDir())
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
	// A cross-site "simple" POST without the token cannot start a chat.
	if resp := e.do(t, http.MethodPost, "/api/chat", map[string]string{"message": "x"},
		"Authorization", "", "Content-Type", "text/plain", "Origin", "https://evil.example"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("CSRF chat: expected 401, got %d", resp.StatusCode)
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
	e.eng.SetCustomProvider(&morningModel{steps: []string{"remember"}, input: json.RawMessage(`{"text":"check flights next Tuesday"}`)})
	resp := e.do(t, http.MethodPost, "/api/chat", map[string]any{"message": "remember check flights next Tuesday", "sync": true})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("chat: %d", resp.StatusCode)
	}
	st := e.state(t)
	if len(st.Messages) < 2 {
		t.Fatalf("expected >= 2 messages, got %d", len(st.Messages))
	}
	if n, err := e.eng.Notebook.Get(st.AboutMe); err != nil || !strings.Contains(n.Body, "check flights next Tuesday") {
		t.Fatalf("About me not updated: %+v %v", n, err)
	}

	resp = e.do(t, http.MethodPost, "/api/settings", map[string]any{
		"openrouter_api_key": "sk-or-secret-test",
		"local_api_key":      "private-local",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settings: %d", resp.StatusCode)
	}
	raw, _ := json.Marshal(e.state(t).Settings)
	if strings.Contains(string(raw), "private-local") || strings.Contains(string(raw), "sk-or-secret-test") {
		t.Fatalf("secrets leaked in public settings: %s", raw)
	}
	st = e.state(t)
	if !st.Settings.HasLocalAPIKey || !st.Settings.HasOpenRouterAPIKey {
		t.Fatalf("unexpected settings: %+v", st.Settings)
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
	e.eng.SetCustomProvider(nil)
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

func TestProjectChatAPI(t *testing.T) {
	e := newEnv(t)
	if err := os.WriteFile(filepath.Join(e.workspace, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.eng.SaveFolder(projects.Project{Name: "demo", Title: "Demo", Root: e.workspace}, true); err != nil {
		t.Fatal(err)
	}
	c, err := e.eng.CreateInFolder(t.Context(), "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	e.eng.SetCustomProvider(&morningModel{steps: []string{"edit_file"}, input: json.RawMessage(`{"path":"a.txt","edits":[{"before":"one","after":"two"}]}`)})
	state := func() (st server.StateResponse) {
		t.Helper()
		if err := json.NewDecoder(e.do(t, "GET", "/api/state?session="+c.ID, nil).Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if state().ChatAuto {
		t.Fatal("a new chat must ask")
	}
	if r := e.do(t, "POST", "/api/chat/access", map[string]any{"session_id": c.ID, "auto": true}); r.StatusCode != 200 || !state().ChatAuto {
		t.Fatal(r.StatusCode)
	}
	if r := e.do(t, "POST", "/api/chat", map[string]any{"session_id": c.ID, "message": "change it", "sync": true}); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	var row engine.ChatMessage
	for _, m := range state().Messages {
		if m.Detail {
			row = m
		}
	}
	var d engine.Detail
	if err := json.NewDecoder(e.do(t, "GET", "/api/chat/activity/"+row.ID+"?session="+c.ID, nil).Body).Decode(&d); err != nil || row.Body != "Changed a.txt" || !strings.Contains(d.Diff, "-one\n+two") {
		t.Fatal(row, d, err)
	}
	if r := e.do(t, "GET", "/api/chat/activity/tool-x-1?session="+c.ID, nil); r.StatusCode != 404 {
		t.Fatal(r.StatusCode)
	}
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
	for path, want := range map[string]int{
		"POST /api/artifacts/focus-board/data/undo": 200, "GET /api/artifacts/trip/versions": 200, "GET /api/artifacts/trip/versions/1": 200,
		"POST /api/artifacts/trip/versions/1/restore": 200, "GET /api/artifacts/trip/versions/7": 404, "GET /api/artifacts/trip/versions/x": 404,
		"POST /api/artifacts/trip/versions/7/restore": 400, "GET /api/artifacts/nothing/versions": 404,
	} {
		method, url, _ := strings.Cut(path, " ")
		if resp := e.do(t, method, url, nil); resp.StatusCode != want {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	if resp := e.do(t, http.MethodDelete, "/api/artifacts/trip", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if resp := e.do(t, http.MethodGet, "/api/artifacts/..%2fsettings", nil); resp.StatusCode == http.StatusOK {
		t.Fatalf("path traversal slug must fail")
	}
}

func TestFoldersAreReadableButOpenOnlyHere(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodGet, "/api/folder/contents?folder=", nil)
	var got struct {
		Places []struct {
			Path  string
			Items []struct{ Name, Page string }
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil || len(got.Places) != 1 || len(got.Places[0].Items) != 2 || got.Places[0].Items[0].Page == "" {
		t.Fatal(got, err)
	}
	if resp := e.do(t, http.MethodGet, "/api/folder/contents?folder=nowhere", nil); resp.StatusCode != 400 {
		t.Fatal(resp.StatusCode)
	}
	// These must never reach the file manager.
	for _, h := range [][2]string{{"X-Forwarded-For", "192.0.2.1"}, {"Forwarded", "for=192.0.2.1"}, {"Origin", "https://example.org"}} {
		if resp := e.do(t, http.MethodPost, "/api/folder/open", map[string]any{"folder": ""}, h[0], h[1]); resp.StatusCode != 403 {
			t.Fatal(h, resp.StatusCode)
		}
	}
}

func TestScheduledChatKeepsGoing(t *testing.T) {
	e := newEnv(t)
	e.eng.SetCustomProvider(&morningModel{create: json.RawMessage(`{"what":"watch the Tauri changelog for v3","next":"6h","asked":true}`)})
	if resp := e.do(t, http.MethodPost, "/api/chat", map[string]any{"message": "watch the Tauri changelog for v3", "sync": true}); resp.StatusCode != http.StatusOK {
		t.Fatalf("chat: %d", resp.StatusCode)
	}
	follow := func(action string, want int) {
		t.Helper()
		if resp := e.do(t, http.MethodPost, "/api/chat/follow", map[string]any{"action": action}); resp.StatusCode != want {
			t.Fatalf("%s: got %d, want %d", action, resp.StatusCode, want)
		}
	}
	st := e.state(t)
	if st.ChatFollow == nil || st.ChatFollow.Next == nil || st.Threads[0].Follow == nil || st.Threads[0].Unread {
		t.Fatalf("%+v", st.ChatFollow)
	}
	before := len(st.Messages)
	follow("check", 200)
	e.eng.Wait()
	st = e.state(t)
	if !st.Threads[0].Unread || len(st.Messages) != before+2 || st.Messages[before].Role != "wake" || len(st.ChatFollow.Log) != 1 {
		t.Fatalf("%+v", st.Messages)
	}
	follow("read", 200)
	follow("stop", 200)
	follow("check", 400)
	follow("bad", 400)
	if st = e.state(t); st.Threads[0].Unread || st.ChatFollow != nil {
		t.Fatalf("%+v", st.Threads)
	}
}

func TestAgentSettings(t *testing.T) {
	log := agentstest.Install(t)
	e := newEnv(t)
	set := func(status int, body map[string]any) {
		t.Helper()
		if r := e.do(t, "POST", "/api/settings", body); r.StatusCode != status {
			t.Fatal(body, r.StatusCode)
		}
	}
	if len(e.state(t).Agents) != 3 || log == "" {
		t.Fatal("agents not found")
	}
	set(400, map[string]any{"provider": "codex"})
	set(400, map[string]any{"agent": map[string]any{"id": "bash", "on": true}})
	set(200, map[string]any{"provider": "codex", "agent": map[string]any{"id": "codex", "on": true}})
	set(400, map[string]any{"agent": map[string]any{"id": "codex", "model": "made-up"}})
	set(200, map[string]any{"agent": map[string]any{"id": "codex", "model": "gpt-small"}})
	if st := e.state(t); st.ChatModel.Model != "gpt-small" || !st.Settings.Agents["codex"].On {
		t.Fatalf("%+v", st.ChatModel)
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

func TestReconcileDelivery(t *testing.T) {
	e := newEnv(t)
	id := "pending-0000000001"
	send := func(id string) int {
		return e.do(t, "POST", "/api/chat", map[string]string{"request_id": id, "session_id": "main", "message": "Just once"}).StatusCode
	}
	settle := func(id string) string {
		r := e.do(t, "POST", "/api/chat/delivery", map[string]string{"id": id, "session": "main"})
		var out struct{ Status string }
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Status
	}
	if send(id) != 202 || send(id) != 202 {
		t.Fatal("duplicate acknowledgment")
	}
	for until := time.Now().Add(3 * time.Second); e.eng.IsBusy() && time.Now().Before(until); {
		time.Sleep(time.Millisecond)
	}
	if settle(id) != "complete" || send(id) != 202 {
		t.Fatal("lost receipt")
	}
	late := "pending-0000000002"
	if settle(late) != "unsent" || send(late) != 409 {
		t.Fatal("late send accepted")
	}
	count := 0
	for _, m := range e.state(t).Messages {
		if m.Role == "user" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("%d messages", count)
	}
}
