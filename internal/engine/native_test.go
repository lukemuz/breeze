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
)

const agentStub = `#!/bin/sh
set -e
test -z "$BREEZE_TOKEN$OPENROUTER_API_KEY" 2>/dev/null || exit 3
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
