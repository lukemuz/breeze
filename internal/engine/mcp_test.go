package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/config"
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

func TestPreferredWorkerReadsAlwaysRequireApproval(t *testing.T) {
	e := newTestEngine(t)
	catalog, _ := setupMCP(t, e)
	read, write := catalog.Tools[0], catalog.Tools[1]
	var calls atomic.Int32
	dispatched := make(chan string, 1)
	e.Workers.SetRunner(func(_ context.Context, _ string, args []string, _ string, _ func(string)) (string, error) {
		calls.Add(1)
		dispatched <- strings.Join(args, " ")
		return "finished", nil
	}, func(bin string) (string, error) { return "/test/" + bin, nil })
	s, err := e.Settings.Update(func(c *config.Settings) {
		c.PreferredWorker = "claude"
		w := c.Workers["claude"]
		w.Enabled = true
		w.ShareReads = true
		w.RequireApproval = false
		c.Workers["claude"] = w
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.chatPrompt(), "Proactively use delegate_claude") {
		t.Fatal("missing preference")
	}
	dispatch := e.buildChatToolset(MainSession, s, read, write).Dispatch()
	run := func(id string) error {
		data, _ := json.Marshal(map[string]any{"prompt": "compare items", "mcp": []string{id}})
		_, err := dispatch["delegate_claude"](t.Context(), data)
		return err
	}
	if run(write.ID) == nil || run("not granted") == nil {
		t.Fatal("ungranted tool enabled")
	}
	done := make(chan error, 1)
	decide := func(approve bool) {
		t.Helper()
		go func() { done <- run(read.ID) }()
		for until := time.Now().Add(time.Second); time.Now().Before(until) && len(e.Approvals.ListPending()) == 0; {
			time.Sleep(time.Millisecond)
		}
		pending := e.Approvals.ListPending()
		if len(pending) != 1 || !strings.Contains(pending[0].Title, read.Label()) {
			t.Fatal(pending)
		}
		var edit *string
		if approve {
			prompt := "edited brief"
			edit = &prompt
		}
		if _, err = e.Approvals.ResolveEdit(pending[0].ID, approve, edit); err != nil {
			t.Fatal(err)
		}
	}
	decide(false)
	if err = <-done; err != nil || calls.Load() != 0 {
		t.Fatal("denied job dispatched", err)
	}
	decide(true)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case args := <-dispatched:
		if !strings.Contains(args, "breeze MCP server") || !strings.Contains(args, "edited brief") || strings.Contains(args, "compare items") || calls.Load() != 1 {
			t.Fatal(args)
		}
	case <-time.After(time.Second):
		t.Fatal("approved job never started")
	}
	// The completion callback writes a report to the session.
	for until := time.Now().Add(time.Second); time.Now().Before(until); {
		history, _, _, _ := e.Messages(t.Context(), MainSession)
		if strings.Contains(fmt.Sprint(history), "finished") {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no worker report in Chat")
}
