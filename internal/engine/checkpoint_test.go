//go:build !windows

package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/agents/agentstest"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/notify"
	"github.com/lukemuz/luft"
)

func TestGitCheckpointUndoAcrossBackends(t *testing.T) {
	agentstest.Install(t)
	for _, kind := range agentKinds {
		t.Run(string(kind), func(t *testing.T) {
			e, ctx := newTestEngine(t), t.Context()
			useAgents(t, e, true)
			root, session := repo(t, e, map[string]string{"a.txt": "before\n", "other.txt": "keep\n"})
			agentChat(t, e, session, kind)

			// Read-only turn produces no checkpoint.
			stop := answer(t, e, yes)
			if _, err := e.SendMessage(ctx, session, "hello"); err != nil {
				t.Fatal(err)
			}
			stop()
			if path := storedMessages(t, e, session); len(path[len(path)-1].Saved) != 0 {
				t.Fatalf("unexpected checkpoint on read-only turn: %+v", path[len(path)-1].Saved)
			}

			// Mutating turn emits a Git checkpoint that UndoSave reverses.
			stop = answer(t, e, yes)
			if _, err := e.SendMessage(ctx, session, "edit a.txt after"); err != nil {
				t.Fatal(err)
			}
			stop()
			if got(t, filepath.Join(root, "a.txt")) != "after\n" {
				t.Fatal("agent did not edit a.txt")
			}
			path := storedMessages(t, e, session)
			saved := path[len(path)-1].Saved
			if len(saved) != 1 || saved[0].Kind != "checkpoint" || saved[0].Title != "a.txt" {
				t.Fatalf("expected single checkpoint save, got %+v", saved)
			}

			// An unrelated edit survives the 3-way undo.
			put(t, filepath.Join(root, "other.txt"), "edited separately\n")
			if err := e.UndoSave(ctx, session, saved[0].ID); err != nil {
				t.Fatal(err)
			}
			if got(t, filepath.Join(root, "a.txt")) != "before\n" {
				t.Fatalf("a.txt not restored: %q", got(t, filepath.Join(root, "a.txt")))
			}
			if got(t, filepath.Join(root, "other.txt")) != "edited separately\n" {
				t.Fatalf("unrelated edit lost: %q", got(t, filepath.Join(root, "other.txt")))
			}
		})
	}
}

func TestGitCheckpointUndoForShellAndConflicts(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	root, session := repo(t, e, map[string]string{"a.txt": "one\n"})
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{
		call(runTool, "r1", json.RawMessage(`{"command":"printf 'two\\n' > a.txt && printf 'new\\n' > extra.txt","outside":true}`)),
		say("Done."),
	}})
	stop := answer(t, e, yes)
	if _, err := e.SendMessage(ctx, session, "Update files"); err != nil {
		t.Fatal(err)
	}
	stop()
	path := storedMessages(t, e, session)
	saved := path[len(path)-1].Saved
	if len(saved) != 1 || saved[0].Kind != "checkpoint" || !strings.Contains(saved[0].Title, "2 files") {
		t.Fatalf("expected 2-file checkpoint, got %+v", saved)
	}

	// Conflicting edit on the same line makes undo refuse safely.
	put(t, filepath.Join(root, "a.txt"), "manual\n")
	if err := e.UndoSave(ctx, session, saved[0].ID); err == nil || !strings.Contains(err.Error(), "a.txt") {
		t.Fatalf("expected conflict error, got %v", err)
	}
	if got(t, filepath.Join(root, "a.txt")) != "manual\n" {
		t.Fatal("failed undo altered a.txt")
	}

	// Once restored to the post-turn text, undo reverts both a.txt and removes extra.txt.
	put(t, filepath.Join(root, "a.txt"), "two\n")
	if err := e.UndoSave(ctx, session, saved[0].ID); err != nil {
		t.Fatal(err)
	}
	if got(t, filepath.Join(root, "a.txt")) != "one\n" {
		t.Fatalf("a.txt not reverted: %q", got(t, filepath.Join(root, "a.txt")))
	}
	if _, err := os.Stat(filepath.Join(root, "extra.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected untracked extra.txt to be removed, err=%v", err)
	}
}

func TestWorktreeGCAndTodayCopyTriage(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	root, session := repo(t, e, map[string]string{"a.txt": "one\n"})
	taskID := taskIn(t, e, session, "Fix copy", call(writeTool, "w1", args{"path": "a.txt", "content": "task\n"}))

	// Even after reading the chat (Unread=false, Follow=nil), Today surfaces the unmerged copy.
	if err := e.MarkRead(ctx, taskID); err != nil {
		t.Fatal(err)
	}
	rep := e.BriefingReport(time.Now())
	found := false
	for _, it := range rep.Items {
		if it.Kind == "copy" && it.Section == "needs" && it.Chat == taskID && strings.Contains(it.Detail, "1 changed file") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected unmerged copy in Today briefing, got %+v", rep.Items)
	}

	// Archiving the task cleans up its worktree copy and clears it from Today.
	if err := e.ArchiveThread(ctx, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.copyDir(taskID)); !os.IsNotExist(err) {
		t.Fatalf("expected archived task copy to be removed, err=%v", err)
	}
	for _, it := range e.BriefingReport(time.Now()).Items {
		if it.Kind == "copy" && it.Chat == taskID {
			t.Fatalf("archived copy remained in Today: %+v", it)
		}
	}

	// Orphaned copy directories are cleaned on startup while active copies stay.
	activeID := taskIn(t, e, session, "Keep copy", call(writeTool, "w2", args{"path": "a.txt", "content": "keep\n"}))
	orphan := filepath.Join(e.DataDir, "copies", "chat-orphan")
	if err := os.MkdirAll(orphan, 0700); err != nil {
		t.Fatal(err)
	}
	e.cleanCopies(ctx)
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("expected orphan copy to be cleaned, err=%v", err)
	}
	if _, err := os.Stat(e.copyDir(activeID)); err != nil {
		t.Fatalf("active copy removed by GC: %v", err)
	}
	if got(t, filepath.Join(root, "a.txt")) != "one\n" {
		t.Fatal("root repo changed unexpectedly")
	}
}

func TestApprovalPushDeepLinks(t *testing.T) {
	e := newTestEngine(t)
	var mu sync.Mutex
	var sent []notify.Message
	gotPush := make(chan notify.Message, 2)
	e.notify = func(_ context.Context, m notify.Message) (bool, error) {
		mu.Lock()
		sent = append(sent, m)
		mu.Unlock()
		gotPush <- m
		return true, nil
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = e.Approvals.Request(t.Context(), MainSession, "run_command", "Run tests", nil)
	}()
	select {
	case m := <-gotPush:
		if !strings.HasPrefix(m.Path, "/?chat=main&approval=") {
			t.Fatalf("expected chat+approval deep link, got %q", m.Path)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for approval push")
	}
	for _, a := range e.Approvals.ListPending() {
		_, _ = e.Approvals.Decide(a.ID, yes(a))
	}
	<-done

	// Non-session approvals link straight to Today.
	if p := approvalPath(e.Approvals.ListAll()[0]); !strings.Contains(p, "approval=") {
		t.Fatal(p)
	}
	_, _ = e.Settings.Update(func(s *config.Settings) { s.Provider = config.ProviderLocal })
	mu.Lock()
	defer mu.Unlock()
	if len(sent) == 0 {
		t.Fatal("expected push recorded")
	}
}
