package connectors

import (
	"github.com/lukemuz/breeze/internal/keystore"

	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type responder func(*http.Request) (*http.Response, error)

func (f responder) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
func TestDisconnectStopsPendingRead(t *testing.T) {
	entered := make(chan struct{})
	calls := 0
	m := NewManagerWithTransport(t.TempDir(), responder(func(r *http.Request) (*http.Response, error) {
		var msg struct {
			Method string
			ID     int
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			return nil, err
		}
		result := map[string]any{}
		switch msg.Method {
		case "initialize":
			result["protocolVersion"] = mcpVersion
		case "tools/list":
			result["tools"] = []any{map[string]any{"name": "web_search_exa", "inputSchema": map[string]string{"type": "object"}}}
		case "tools/call":
			calls++
			close(entered)
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if _, err := m.Start(ctx, "exa", "", Setup{Action: "connect"}); err != nil {
		t.Fatal(err)
	}
	all, err := m.Catalog()
	if err != nil || len(all) != 1 {
		t.Fatal(err, all)
	}
	tool := all[0].Tools[0]
	done := make(chan error, 1)
	go func() { _, err := tool.Call(ctx, m.dir, "{}"); done <- err }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("MCP read didn't start")
	}
	if _, err = m.Start(ctx, "exa", "", Setup{Action: "disconnect", Revision: "old"}); err == nil {
		t.Fatal("stale disconnect accepted")
	}
	if _, err = m.Start(ctx, "exa", "", Setup{Action: "disconnect", Revision: all[0].Revision}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("disconnect failed to cancel read")
	}
	if _, err := tool.Call(ctx, m.dir, "{}"); err == nil || calls != 1 {
		t.Fatal("revoked tool usable")
	}
}

func TestCancelledLoginAndRedirect(t *testing.T) {
	calls := 0
	m := NewManagerWithTransport(t.TempDir(), responder(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://another.example/"}}, Body: http.NoBody}, nil
	}))
	setup := Setup{Action: "connect", ClientID: "test", ClientSecret: "secret"}
	link, err := m.Start(t.Context(), "calendar", "http://127.0.0.1:8787/oauth/callback", setup)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(link)
	if _, err = m.Start(t.Context(), "calendar", "", Setup{Action: "disconnect"}); err != nil {
		t.Fatal(err)
	}
	if err = m.Complete(t.Context(), u.Query().Get("state"), "code"); err == nil || calls != 0 {
		t.Fatal("cancelled callback exchanged")
	}
	if _, err = m.Start(t.Context(), "github", "", Setup{Action: "connect", Token: "token-value"}); err == nil || calls != 1 {
		t.Fatal("redirect followed")
	}
	if _, err = m.Start(t.Context(), "gmail", "", Setup{Action: "connect", Token: "arbitrary"}); err == nil {
		t.Fatal("wrong credential type")
	}
	if _, err = m.Start(t.Context(), "https://another.example/", "", setup); err == nil {
		t.Fatal("unreviewed destination")
	}
}

func TestProtectedKeyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", path)
	if err := os.WriteFile(path, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := keystore.Key(t.Context(), "", false); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := keystore.Key(t.Context(), "", false); err == nil {
		t.Fatal("insecure permissions accepted")
	}
}

func TestRemoteReplies(t *testing.T) {
	for _, data := range []string{`{}`, `{"jsonrpc":"2.0","id":2,"result":{}}`, `{"jsonrpc":"2.0","id":1,"error":{"message":"echoed secret"}}`} {
		if _, err := readReply(strings.NewReader(data), "application/json", 1); err == nil || strings.Contains(err.Error(), "echoed secret") {
			t.Fatal(err)
		}
	}
	for _, data := range []string{`{"isError":true}`, `{"structuredContent":{"id":"draft"}}`, `{"content":[{"type":"text","text":"done!"}]}`} {
		if _, err := draftReceipt(json.RawMessage(data)); err == nil {
			t.Fatal("unverified receipt accepted")
		}
	}
}

func TestApplicationFilePermissions(t *testing.T) {
	m := NewManager(t.TempDir())
	p, _ := lookup("gmail")
	file := filepath.Join(m.dir, "oauth-clients.json")
	if err := os.WriteFile(file, []byte(`{"google":{"client_id":"fixture","client_secret":"private"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if m.app(p).ID != "fixture" {
		t.Fatal("private client unavailable")
	}
	if err := os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	if m.app(p).ID != "" {
		t.Fatal("client with broad permissions accepted")
	}
}

func TestRemoteGrantBindsSchemaValues(t *testing.T) {
	m := NewManager(t.TempDir())
	p, _ := lookup("calendar")
	id := func(schema string) string {
		return p.tool(account{Generation: "grant"}, definition{Name: "list_events", Schema: json.RawMessage(schema)}, m).ID
	}
	a := id(`{"type":"object","properties":{"limit":{"maximum":9007199254740992,"type":"number"}}}`)
	if a != id(`{"properties":{"limit":{"type":"number","maximum":9007199254740992}},"type":"object"}`) {
		t.Fatal("object key order invalidated the grant")
	}
	if a == id(`{"properties":{"limit":{"type":"number","maximum":9007199254740993}},"type":"object"}`) {
		t.Fatal("numeric scope change failed to invalidate the grant")
	}
}

func TestSnapshotInvalidation(t *testing.T) {
	m := NewManager(t.TempDir())
	db := database{Accounts: map[string]account{"gmail": {Generation: "first", Definitions: []definition{{Name: "get_thread", Schema: json.RawMessage(`{"type":"object"}`)}}}}}
	if err := m.write(db); err != nil {
		t.Fatal(err)
	}
	first, servers, _, problem := m.Snapshot()
	if problem != "" || len(servers) != 1 || len(first) == 0 {
		t.Fatal(problem)
	}
	cached := m.snapshot
	servers[0].Tools[0].Name = "edited"
	first[0].Revision = "edited"
	m.pending["calendar"] = &login{until: time.Now().Add(time.Minute)}
	next, servers, _, _ := m.Snapshot()
	if cached != m.snapshot || next[0].Revision != "first" || servers[0].Tools[0].Name != "get_thread" || !next[1].Pending {
		t.Fatal("stale or aliased snapshot")
	}
	if err := m.disconnect("gmail", "first"); err != nil {
		t.Fatal(err)
	}
	_, servers, _, _ = m.Snapshot()
	if len(servers) != 0 {
		t.Fatal("disconnect left old grant in snapshot")
	}
	if err := os.WriteFile(filepath.Join(m.dir, "connectors.json"), []byte("malformed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, problem = m.Snapshot(); problem == "" {
		t.Fatal("missed external configuration edit")
	}
}
