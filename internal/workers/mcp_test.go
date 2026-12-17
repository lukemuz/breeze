package workers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/connectors"
)

type searchTransport struct{ calls int }

func (f *searchTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var req struct {
		ID     int
		Method string
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return nil, err
	}
	result := map[string]any{}
	switch req.Method {
	case "initialize":
		result["protocolVersion"] = "2025-06-18"
	case "tools/list":
		result["tools"] = []any{map[string]any{"name": "web_search_exa", "inputSchema": map[string]string{"type": "object"}}}
	case "tools/call":
		f.calls++
		result["content"] = []any{map[string]string{"type": "text", "text": "confirmed source"}}
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
}
func TestWorkerBreezeReads(t *testing.T) {
	f := &searchTransport{}
	m := connectors.NewManagerWithTransport(t.TempDir(), f)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	if _, err := m.Start(ctx, "exa", "", connectors.Setup{Action: "connect"}); err != nil {
		t.Fatal(err)
	}
	catalog, _ := m.Catalog()
	grant := catalog[0]
	server, err := newJobServer(ctx, Reads{m, []string{grant.Tools[0].ID}}, "127.0.0.1:4321")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, name, secret string, code int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "http://127.0.0.1:4321/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{"name":"`+name+`","arguments":{}}}`))
		w := httptest.NewRecorder()
		r.Header.Set("Authorization", "Bearer "+secret)
		server.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("unexpected MCP status %d", w.Code)
		}
		return w.Body.String()
	}
	name := "read1_exa_web_search_exa"
	call("tools/list", "", "wrong", 401)
	if !strings.Contains(call("tools/list", "", server.secret, 200), name) {
		t.Fatal("missing allowed read")
	}
	if !strings.Contains(call("tools/call", "unknown", server.secret, 200), "-32602") {
		t.Fatal("unknown call accepted")
	}
	if !strings.Contains(call("tools/call", name, server.secret, 200), "confirmed source") {
		t.Fatal("read failed")
	}
	for _, cli := range []string{"claude", "codex"} {
		_, base, err := BuildArgs(cli, "job", config.WorkerConfig{})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/without/launching/"+cli, base...)
		cleanup, err := server.configure(cmd)
		if err != nil {
			t.Fatal(err)
		}
		args := strings.Join(cmd.Args, " ")
		if strings.Contains(args, server.secret) {
			t.Fatal("secret in arguments")
		}
		if cli == "codex" {
			if !slices.Contains(cmd.Env, jobToken+"="+server.secret) || !strings.Contains(args, "bearer_token_env_var") {
				t.Fatal(args)
			}
			cleanup()
		} else {
			if strings.Count(args, "--allowedTools") != 1 || !strings.Contains(args, "WebFetch,mcp__breeze__"+name) {
				t.Fatal("Breeze reads must extend the existing CLI allowlist")
			}
			path := cmd.Args[slices.Index(cmd.Args, "--mcp-config")+1]
			file, err := os.ReadFile(path)
			info, _ := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0600 || !strings.Contains(string(file), server.secret) || !strings.Contains(args, "--strict-mcp-config") || !strings.Contains(args, "mcp__breeze__"+name) {
				t.Fatal("incorrect worker config")
			}
			cleanup()
			if _, err = os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("worker config still present")
			}
		}
	}
	if _, err = m.Start(ctx, "exa", "", connectors.Setup{Action: "disconnect", Revision: grant.Revision}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(call("tools/call", name, server.secret, 200), `"isError":true`) || f.calls != 1 {
		t.Fatal("access survived disconnect")
	}
	stop()
	call("tools/list", "", server.secret, 401)
}
