package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/workers"
	"github.com/lukemuz/luft"
)

func TestResolveWorkDir(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "a", "b"), 0o755)
	outside := t.TempDir()
	_ = os.Symlink(outside, filepath.Join(root, "escape"))

	ok := map[string]string{"": root, "a": filepath.Join(root, "a"), filepath.Join(root, "a", "b"): filepath.Join(root, "a", "b")}
	for in, want := range ok {
		got, err := ResolveWorkDir(root, in)
		wantResolved, _ := filepath.EvalSymlinks(want)
		if err != nil || got != wantResolved {
			t.Errorf("ResolveWorkDir(%q) = %q, %v; want %q", in, got, err, wantResolved)
		}
	}
	for _, bad := range []string{"..", "../..", "/etc", "escape", "a/../../x"} {
		if _, err := ResolveWorkDir(root, bad); err == nil {
			t.Errorf("ResolveWorkDir(%q) should fail", bad)
		}
	}
	if _, err := ResolveWorkDir("", "x"); err != ErrNoWorkspaceRoot {
		t.Errorf("expected ErrNoWorkspaceRoot, got %v", err)
	}
}

// gatedProvider blocks until released, then replies with fixed text.
type gatedProvider struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (p *gatedProvider) Call(ctx context.Context, req luft.ProviderRequest) (luft.ProviderResponse, error) {
	p.once.Do(func() { close(p.entered) })
	select {
	case <-p.release:
	case <-ctx.Done():
		return luft.ProviderResponse{}, ctx.Err()
	}
	return luft.ProviderResponse{Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "reply"}}, StopReason: "end_turn"}, nil
}

func (p *gatedProvider) Stream(ctx context.Context, req luft.ProviderRequest, _ func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	return p.Call(ctx, req)
}

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := New(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func storedMessages(t *testing.T, e *Engine, session string) []chats.Message {
	t.Helper()
	c, err := e.Chats.Get(t.Context(), session)
	if err != nil {
		t.Fatal(err)
	}
	path, err := e.Chats.Messages(t.Context(), c.Head)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestJobReportDuringTurnIsNotLost(t *testing.T) {
	e := newTestEngine(t)
	p := &gatedProvider{entered: make(chan struct{}), release: make(chan struct{})}
	e.SetCustomProvider(p)

	done := make(chan error, 1)
	go func() {
		_, err := e.SendMessage(context.Background(), MainSession, "hello")
		done <- err
	}()
	<-p.entered
	// A background job finishes while the model is still thinking.
	e.onWorkerJobDone(MainSession, "Claude Code", workers.Job{ID: "job_1", Status: workers.JobDone, Summary: "the report"}, nil)
	close(p.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	msgs, _, _, _ := e.Messages(context.Background(), MainSession)
	var bodies []string
	for _, m := range msgs {
		bodies = append(bodies, m.Body)
	}
	joined := strings.Join(bodies, "|")
	if len(bodies) != 3 || bodies[0] != "hello" || !strings.Contains(bodies[1], "reply") || !strings.Contains(bodies[2], "the report") {
		t.Fatalf("expected user message, reply and job report to survive, got %q", joined)
	}
}

func TestFullHistoryIsPersistedDespiteContextTrimming(t *testing.T) {
	e := newTestEngine(t)
	_, _ = e.Settings.Update(func(s *config.Settings) { s.Provider = config.ProviderMock })
	big := strings.Repeat("lorem ipsum dolor sit amet ", 1500) // ~10k tokens per message
	for i := 0; i < 6; i++ {
		if _, err := e.SendMessage(context.Background(), MainSession, big); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(storedMessages(t, e, MainSession)); n != 12 {
		t.Fatalf("expected all 12 messages persisted (6 user + 6 assistant), got %d", n)
	}
}

func TestArchivingTheMainChatStartsAnother(t *testing.T) {
	e := newTestEngine(t)
	_, _ = e.Settings.Update(func(s *config.Settings) { s.Provider = config.ProviderMock })
	if _, err := e.SendMessage(t.Context(), MainSession, "keep me"); err != nil {
		t.Fatal(err)
	}
	if err := e.ArchiveThread(t.Context(), MainSession); err != nil {
		t.Fatal(err)
	}
	if msgs, _, _, _ := e.Messages(t.Context(), MainSession); len(msgs) != 0 {
		t.Fatalf("expected empty main chat, got %d", len(msgs))
	}
	if all, err := e.Archives(t.Context(), "keep me"); err != nil || len(all) != 1 || all[0].ID == MainSession {
		t.Fatalf("expected an archived chat, got %v %v", all, err)
	}
}
