package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/agents/agentstest"
	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/localfile"
	"github.com/lukemuz/luft"
)

// Serve two pages. Only the local config may authorize automatic reads, even
// when a server advertises a read-only hint on a write.
func TestMCPProcess(t *testing.T) {
	log := os.Getenv("BREEZE_MCP_LOG")
	if log == "" {
		return
	}
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var req struct {
			ID     int
			Method string
			Params struct {
				Cursor, Name string
				Arguments    json.RawMessage
			}
		}
		if in.Decode(&req) != nil {
			return
		}
		result := map[string]any{}
		switch req.Method {
		case "initialize":
			if os.WriteFile(log+".started", []byte("ok"), 0600) != nil {
				os.Exit(1)
			}
		case "notifications/initialized":
			continue
		case "tools/list":
			name := "lookup"
			if req.Params.Cursor == "" {
				result["nextCursor"] = "page2"
			} else if req.Params.Cursor == "page2" {
				name = "reserve"
			} else {
				os.Exit(2)
			}
			schema := map[string]any{"type": "object"}
			if os.Getenv("BREEZE_MCP_CHANGE") != "" {
				schema["additionalProperties"] = false
			}
			result["tools"] = []any{map[string]any{"name": name, "inputSchema": schema, "annotations": map[string]bool{"readOnlyHint": true}}}
		case "tools/call":
			file, err := os.OpenFile(log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
			if err != nil {
				os.Exit(3)
			}
			fmt.Fprintln(file, req.Params.Name, string(req.Params.Arguments))
			file.Close()
			result["content"] = []any{map[string]string{"type": "text", "text": "confirmed " + req.Params.Name}}
		default:
			os.Exit(4)
		}
		if out.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}) != nil {
			os.Exit(5)
		}
	}
}

func setupMCP(t *testing.T, e *Engine) (connectors.Server, func() string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "log")
	t.Setenv("BREEZE_MCP_LOG", path)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := []connectors.Connector{{Info: connectors.Info{ID: "local", Description: "Test tool server"}, Command: exe, Args: []string{"-test.run=^TestMCPProcess$"}, ReadOnly: []string{"lookup"}}}
	if err := localfile.Save(filepath.Join(e.DataDir, "connectors.json"), cfg); err != nil {
		t.Fatal(err)
	}
	catalog, err := connectors.Catalog(e.DataDir)
	if err != nil || len(catalog) != 1 || len(catalog[0].Tools) > 0 {
		t.Fatalf("before discovery %+v %v", catalog, err)
	}
	if _, err := os.Stat(path + ".started"); !os.IsNotExist(err) {
		t.Fatal("catalog started executable")
	}
	if err := connectors.Configure(t.Context(), e.DataDir, "local", catalog[0].Revision, false); err != nil {
		t.Fatal(err)
	}
	catalog, err = connectors.Catalog(e.DataDir)
	if err != nil || len(catalog) != 1 || len(catalog[0].Tools) != 2 || !catalog[0].Tools[0].ReadOnly || catalog[0].Tools[1].ReadOnly {
		t.Fatalf("after discovery %+v %v", catalog, err)
	}
	return catalog[0], func() string { b, _ := os.ReadFile(path); return string(b) }
}

type toolSequence struct {
	steps []string
	step  atomic.Int32
}

func (p *toolSequence) Call(_ context.Context, _ luft.ProviderRequest) (luft.ProviderResponse, error) {
	i := int(p.step.Add(1)) - 1
	if i >= len(p.steps) {
		return luft.ProviderResponse{Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "finished"}}, StopReason: "end_turn"}, nil
	}
	input := json.RawMessage(`{"prompt":"request","subject":"original"}`)
	return luft.ProviderResponse{Content: []luft.ContentBlock{{Type: luft.TypeToolUse, Name: p.steps[i], ID: fmt.Sprint("step", i), Input: input}}, StopReason: "tool_use"}, nil
}
func (p *toolSequence) Stream(ctx context.Context, r luft.ProviderRequest, _ func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	return p.Call(ctx, r)
}

func TestChatToolScope(t *testing.T) {
	e := newTestEngine(t)
	server, calls := setupMCP(t, e)
	read, write := server.Tools[0], server.Tools[1]
	if _, ok := e.buildChatToolset(MainSession, e.Settings.Get()).Dispatch()[read.ID]; ok {
		t.Fatal("unselected tool exposed")
	}
	e.SetCustomProvider(&toolSequence{steps: []string{read.ID, write.ID}})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := e.SendMessage(ctx, MainSession, "Look up options", read.ID, write.ID); done <- err }()
	for len(e.Approvals.ListPending()) == 0 && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	pending := e.Approvals.ListPending()
	if len(pending) != 1 || !strings.Contains(pending[0].Title, write.Label()) || !strings.Contains(pending[0].Detail, "original") || !strings.HasPrefix(calls(), "lookup ") || strings.Contains(calls(), "reserve") {
		t.Fatalf("pending %+v calls %q", pending, calls())
	}
	e.Approvals.Resolve(pending[0].ID, false)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	history, _, _, _ := e.Messages(ctx, MainSession)
	if strings.Contains(calls(), "reserve") || !strings.Contains(fmt.Sprint(history), "Declined or failed · "+write.Label()) {
		t.Fatalf("denied request %+v %q", history, calls())
	}
}

func TestToolChangesRevokeAccess(t *testing.T) {
	e := newTestEngine(t)
	server, _ := setupMCP(t, e)
	read := server.Tools[0]
	t.Setenv("BREEZE_MCP_CHANGE", "yes")
	if _, err := read.Call(t.Context(), e.DataDir, "{}"); err == nil {
		t.Fatal("changed schema accepted")
	}
	t.Setenv("BREEZE_MCP_CHANGE", "")
	for _, disconnect := range []bool{true, false} {
		if err := connectors.Configure(t.Context(), e.DataDir, server.ID, server.Revision, disconnect); err != nil {
			t.Fatal(err)
		}
		if _, err := connectors.Resolve(e.DataDir, []string{read.ID}); err == nil {
			t.Fatal("revoked read grant usable")
		}
	}
}

func TestSkillGuidance(t *testing.T) {
	e := newTestEngine(t)
	fn := e.skillBinding().Func
	body, err := fn(t.Context(), []byte(`{"name":"travel"}`))
	if err != nil || !strings.Contains(body, "baggage") {
		t.Fatal(body, err)
	}
	dir := filepath.Join(e.DataDir, "skills")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "travel.md"), []byte("Prefer trains"), 0600); err != nil {
		t.Fatal(err)
	}
	body, err = fn(t.Context(), []byte(`{"name":"travel"}`))
	if body != "Prefer trains" || err != nil {
		t.Fatal(body, err)
	}
	if _, err := fn(t.Context(), []byte(`{"name":"../profile"}`)); err == nil {
		t.Fatal("read arbitrary file")
	}
}

func TestAgentsUseConnectedServices(t *testing.T) {
	log := agentstest.Install(t)
	e := newTestEngine(t)
	catalog, _ := setupMCP(t, e)
	read, write := catalog.Tools[0], catalog.Tools[1]
	useAgents(t, e, true)
	agentChat(t, e, MainSession, "claude")
	stop := answer(t, e, func(approvals.Item) approvals.Decision { return approvals.Decision{} })
	if _, err := e.SendMessage(t.Context(), MainSession, "tool "+write.ID+" {}", read.ID, write.ID); err != nil {
		t.Fatal(err)
	}
	if asked := stop(); len(asked) != 1 {
		t.Fatal("a change needs approval", asked)
	}
	if run := agentstest.Last(t, log, "claude"); !slices.Contains(run.Tools, read.ID) || !slices.Contains(run.Tools, write.ID) {
		t.Fatal(run.Tools)
	}
}
