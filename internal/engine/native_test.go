//go:build !windows

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/projects"
)

const agentStub = `#!/bin/sh
set -e
test -z "$BREEZE_TOKEN$OPENROUTER_API_KEY" 2>/dev/null || exit 3
if test "$1" = --print; then
  echo '{"type":"control_response","response":{"request_id":"models","response":{"models":[{"value":"sonnet","displayName":"Sonnet"},{"value":"opus","displayName":"Opus"}]}}}'
  exit 0
fi
if test "$1" = models; then
  printf 'Fetching available models...\nexample-high\tExample (High)\nexample-low\tExample (Low)\n'
  exit 0
fi
printf '%s\n' "$@" > "$TEST_ROOT/args"
printf '%s\n' "$PWD" > "$TEST_ROOT/dir"
/bin/cat > "$TEST_ROOT/input"
if test -f "$TEST_ROOT/hang"; then exec /bin/sleep 60; fi
if test -f "$TEST_ROOT/error"; then echo "Error: authentication required. private diagnostic" >&2; exit 1; fi
case "$0" in
  *claude)
    echo '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Claude answer"}}}'
    echo '{"type":"result","subtype":"success","session_id":"session-claude","result":"Claude answer"}'
    ;;
  *agy)
    echo '{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"Gemini answer"}}'
    echo '{"event":"result","result":{"conversation_id":"session-agy","status":"SUCCESS","response":"Gemini answer"}}'
    ;;
esac
`

func installedTestAgents(t *testing.T) (*Engine, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TEST_ROOT", dir)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("PATH", dir)
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("BREEZE_TOKEN", "secret")
	for _, bin := range []string{"claude", "agy"} {
		if err := os.WriteFile(filepath.Join(dir, bin), []byte(agentStub), 0700); err != nil {
			t.Fatal(err)
		}
	}
	e := newTestEngine(t)
	t.Cleanup(func() { _ = e.Chats.Close() })
	return e, dir
}

func chatAccess(t *testing.T, e *Engine, on bool) {
	t.Helper()
	_, err := e.Settings.Update(func(cfg *config.Settings) {
		for _, id := range []string{"agy", "claude"} {
			w := cfg.Workers[id]
			w.Chat = on
			w.Mode = config.WorkerModeAcceptEdits
			cfg.Workers[id] = w
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

func capture(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestChatAgents(t *testing.T) {
	for _, tc := range []struct {
		p           config.ProviderKind
		reply, flag string
	}{
		{config.ProviderClaudeCode, "Claude answer", "--resume"},
		{config.ProviderAntigravity, "Gemini answer", "--conversation"},
	} {
		t.Run(string(tc.p), func(t *testing.T) {
			e, dir := installedTestAgents(t)
			ctx := t.Context()
			m := cliChoice(e.Settings.Get(), tc.p)
			if e.SetChatModel(ctx, MainSession, m) == nil {
				t.Fatal("unapproved CLI could be chosen")
			}
			chatAccess(t, e, true)
			list, err := e.Models(ctx)
			if err != nil || !slices.ContainsFunc(list, func(o ModelOption) bool { return o.ModelChoice == m }) {
				t.Fatal("missing CLI", err)
			}
			if err = e.SetChatModel(ctx, MainSession, m); err != nil {
				t.Fatal(err)
			}
			send := func(id, text string) string {
				t.Helper()
				reply, err := e.SendMessage(ctx, id, text)
				if err != nil || reply.Body != tc.reply {
					t.Fatalf("reply %q, %v", reply.Body, err)
				}
				return capture(t, dir, "args")
			}
			args := send(MainSession, "first prompt")
			if strings.Contains(args, tc.flag) || strings.Contains(args, "first prompt") || strings.Contains(args, "accept") || strings.Contains(args, "--continue") || strings.Contains(args, "--no-session-persistence") {
				t.Fatalf("unsafe args: %s", args)
			}
			if tc.p == "agy" && (!strings.Contains(args, "--sandbox") || !strings.Contains(args, "command(*)")) ||
				tc.p == "claude" && (!strings.Contains(args, "--restricted") || !strings.Contains(args, "--strict-mcp-config")) {
				t.Fatal(args)
			}
			cwd := capture(t, dir, "dir")
			if cwd == e.Settings.Get().WorkspaceRoot || cwd == e.DataDir {
				t.Fatal("unsafe directory")
			}
			args = send(MainSession, "second prompt")
			if !strings.Contains(args, tc.flag+"\nsession-"+string(tc.p)) || strings.Contains(capture(t, dir, "input"), "first prompt") {
				t.Fatal("failed to resume", args)
			}
			path := storedMessages(t, e, MainSession)
			if len(path) != 4 || path[1].Native != nil || path[3].Native == nil || *path[3].Model != m {
				t.Fatal("incorrect saved session")
			}
			thread, err := e.CreateThread(ctx, "other")
			if err != nil {
				t.Fatal(err)
			}
			if err = e.SetChatModel(ctx, thread.ID, m); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(send(thread.ID, "other prompt"), tc.flag) || cwd == capture(t, dir, "dir") || strings.Contains(capture(t, dir, "input"), "first prompt") {
				t.Fatal("session crossed chats")
			}
			if _, err = e.SendChatRequest(ctx, ChatRequest{Retry: true}); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(capture(t, dir, "args"), tc.flag) || !strings.Contains(capture(t, dir, "input"), "first prompt") {
				t.Fatal("retry did not rebuild history")
			}
			n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Shared", Access: "general"}, Body: "new live content"})
			if err != nil {
				t.Fatal(err)
			}
			if err = e.SetChatNotes(ctx, MainSession, []string{n.ID}); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(send(MainSession, "with note"), tc.flag) || !strings.Contains(capture(t, dir, "input"), "new live content") {
				t.Fatal("context change missed")
			}
			if err = e.SetChatNotes(ctx, MainSession, nil); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(send(MainSession, "without"), tc.flag) || strings.Contains(capture(t, dir, "input"), "new live content") {
				t.Fatal("removed note still visible")
			}
			chatAccess(t, e, false)
			before := len(storedMessages(t, e, MainSession))
			if _, err = e.SendMessage(ctx, MainSession, "blocked"); err == nil || len(storedMessages(t, e, MainSession)) != before {
				t.Fatal("revoked agent accepted turn")
			}
		})
	}
}

func TestNativeHandoffAndStop(t *testing.T) {
	e, dir := installedTestAgents(t)
	ctx := t.Context()
	chatAccess(t, e, true)
	client := &replyProvider{replies: []string{"Breeze answer"}}
	e.SetCustomProvider(client)
	if _, err := e.SendMessage(ctx, MainSession, "original"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []config.ProviderKind{"claude", "agy"} {
		if err := e.SetChatModel(ctx, MainSession, cliChoice(e.Settings.Get(), p)); err != nil {
			t.Fatal(err)
		}
		if _, err := e.SendMessage(ctx, MainSession, "next"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(capture(t, dir, "input"), "Breeze answer") || strings.Contains(capture(t, dir, "args"), "session-") {
			t.Fatal("missing handoff")
		}
	}
	if len(client.seen) != 1 {
		t.Fatal("unexpected secondary model calls")
	}
	if err := os.WriteFile(filepath.Join(dir, "error"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SendMessage(ctx, MainSession, "fail"); err == nil || !strings.Contains(err.Error(), "agy login") || strings.Contains(err.Error(), "private diagnostic") {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hang"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := e.SendMessage(short, MainSession, "stop"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if e.IsBusy() {
		t.Fatal("stopped turn still running")
	}
}

func TestAgentModelSelection(t *testing.T) {
	e, dir := installedTestAgents(t)
	chatAccess(t, e, true)
	ctx := t.Context()
	for _, tc := range []struct {
		provider      config.ProviderKind
		first, second string
	}{
		{"claude", "opus", "sonnet"}, {"agy", "example-high", "example-low"},
	} {
		list, err := e.AgentModels(ctx, tc.provider)
		if err != nil || len(list) != 3 {
			t.Fatal(list, err)
		}
		thread, err := e.CreateThread(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		choose := func(model string) error {
			return e.SetChatModel(ctx, thread.ID, ModelChoice{Provider: tc.provider, Model: model})
		}
		if choose("--invalid") == nil {
			t.Fatal("accepted model outside catalog")
		}
		for _, model := range []string{tc.first, tc.second, "default"} {
			if err := choose(model); err != nil {
				t.Fatal(err)
			}
			if _, err := e.SendMessage(ctx, thread.ID, "test"); err != nil {
				t.Fatal(err)
			}
			args := capture(t, dir, "args")
			if strings.Contains(args, "--resume") || strings.Contains(args, "--conversation") ||
				(model == "default" && strings.Contains(args, "--model")) ||
				(model != "default" && !strings.Contains(args, "--model\n"+model)) {
				t.Fatal("unexpected model or reused session", args)
			}
			if e.Settings.Get().Workers[string(tc.provider)].ChatModel != "" {
				t.Fatal("overwrote defaults")
			}
		}
	}
}

func TestNativeProjectPermissions(t *testing.T) {
	e, home := installedTestAgents(t)
	chatAccess(t, e, true)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	root := filepath.Join(home, "Projects")
	if err := os.MkdirAll(filepath.Join(root, "alpha"), 0700); err != nil {
		t.Fatal(err)
	}
	parent, err := e.SaveFolder(projects.Project{Name: "Projects", Title: "Projects", Root: root}, true)
	if err != nil {
		t.Fatal(err)
	}
	alpha, err := e.WorkInFolder(parent.Name, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	library, err := e.nativeLibrary("")
	if err != nil || library.workspace != "" || !strings.Contains(library.prompt(), "~/Projects") || strings.Contains(library.prompt(), "alpha") {
		t.Fatal("general chat must know links, not all children", library, err)
	}
	chat, err := e.CreateInFolder(ctx, alpha.Name, "")
	if err != nil {
		t.Fatal(err)
	}
	model := cliChoice(e.Settings.Get(), config.ProviderClaudeCode)
	if err = e.SetChatModel(ctx, chat.ID, model); err != nil {
		t.Fatal(err)
	}
	work := Work{Folder: alpha.Name, Destination: model}
	req := ChatRequest{SessionID: chat.ID, Text: "test", Work: &work}
	if _, err = e.SendChatRequest(ctx, req); err == nil {
		t.Fatal("accepted stale workspace")
	}
	work.AgentWorkspace = true
	const script = `#!/bin/sh
pwd > "$TEST_ROOT/dir"
printf '%s\n' "$@" > "$TEST_ROOT/args"
IFS= read -r line
echo '{"type":"control_request","request_id":"outside","request":{"subtype":"can_use_tool","tool_name":"Read","input":{"file_path":"../beta/readme"}}}'
IFS= read -r line
printf '%s' "$line" > "$TEST_ROOT/decision"
echo '{"type":"result","subtype":"success","session_id":"c1","result":"Finished"}'
`
	if err = os.WriteFile(filepath.Join(home, "claude"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		work.AgentAuto = i == 2
		done := make(chan error, 1)
		go func() { _, err := e.SendChatRequest(ctx, req); done <- err }()
		for len(e.Approvals.ListPending()) == 0 {
			select {
			case err := <-done:
				t.Fatal("no approval", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Millisecond):
			}
		}
		item := e.Approvals.ListPending()[0]
		if item.SessionID != chat.ID || item.CanAlways || !strings.Contains(item.Detail, "../beta/readme") || capture(t, home, "dir") != alpha.Root {
			t.Fatal(item)
		}
		args := capture(t, home, "args")
		if strings.Contains(args, "--resume") != (i == 1) || strings.Contains(args, "--permission-mode\nauto") != work.AgentAuto || strings.Contains(args, "bypass") {
			t.Fatal(args)
		}
		if i == 2 {
			parent.Root = ""
			if _, err = e.SaveFolder(parent, true); err != nil {
				t.Fatal(err)
			}
			if err = <-done; err == nil || len(e.Approvals.ListPending()) > 0 {
				t.Fatal("unlink did not stop agent", err)
			}
			if child, err := e.Projects.Get(alpha.Name); err != nil || child.AgentWorkspace {
				t.Fatal(child, err)
			}
			return
		}
		if _, err = e.Approvals.Resolve(item.ID, i == 1); err != nil {
			t.Fatal(err)
		}
		if err = <-done; err != nil {
			t.Fatal(err)
		}
		reply := capture(t, home, "decision")
		if !strings.Contains(reply, `"request_id":"outside"`) || strings.Contains(reply, `"behavior":"allow"`) != (i == 1) {
			t.Fatal(reply)
		}
	}
}
