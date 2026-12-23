package engine

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/notebook"
)

type response struct {
	status int
	body   string
}

func (r response) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: r.status, Request: req, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader(r.body))}, nil
}

func TestScopedAccessAndAsyncChat(t *testing.T) {
	e := newTestEngine(t)
	n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Confidential"}, Body: "my private body"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(e.chatPrompt(), n.Body) {
		t.Fatal("unauthorized context")
	}
	if e.separateWorkspace(filepath.Dir(e.DataDir)) || e.separateWorkspace(filepath.Join(e.DataDir, "notebook")) || !e.separateWorkspace(t.TempDir()) {
		t.Fatal("workspace overlap")
	}
	p := &gatedProvider{entered: make(chan struct{}), release: make(chan struct{})}
	e.SetCustomProvider(p)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err = e.StartChat(ctx, "chat-missing", "hello"); err != ErrSession || e.IsBusy() {
		t.Fatal("started a chat that does not exist", err)
	}
	n.Access = "local"
	n, err = e.Notebook.Save(n)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.CreateThread(ctx, "", n.ID); err == nil {
		t.Fatal("attached a local-only note")
	}
	n.Access = "general"
	n, err = e.Notebook.Save(n)
	if err != nil {
		t.Fatal(err)
	}
	th, err := e.CreateThread(ctx, "", n.ID)
	if err != nil {
		t.Fatal(err)
	}
	id := th.ID
	if err = e.StartChat(ctx, id, "hello"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.entered:
	case <-ctx.Done():
		t.Fatal("chat never started")
	}
	if err = e.StartChat(ctx, id, "busy"); err != ErrBusy {
		t.Fatalf("busy %v", err)
	}
	m, _, _, _ := e.Messages(ctx, id)
	_, _, draft, activity := e.Messages(ctx, MainSession)
	if len(m) != 1 || draft != "" || activity != "" {
		t.Fatal("chat acknowledgement or isolation")
	}
	if err = e.StartChat(ctx, MainSession, "parallel"); err != nil || !e.SessionBusy(id) || !e.SessionBusy(MainSession) {
		t.Fatalf("parallel chat: %v", err)
	}
	if err = e.ArchiveThread(ctx, id); err != ErrBusy {
		t.Fatal("archived running chat")
	}
	if !e.CancelChat(MainSession) {
		t.Fatal("main was not running")
	}
	for e.SessionBusy(MainSession) && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	if !e.SessionBusy(id) {
		t.Fatal("cancel crossed sessions")
	}
	close(p.release)
	for e.IsBusy() && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	if e.IsBusy() {
		t.Fatal("failed to complete turn")
	}
}

func TestChatWriteRequiresReview(t *testing.T) {
	e := newTestEngine(t)
	ts := e.buildChatToolset(MainSession, e.Settings.Get())
	for _, b := range ts.Bindings {
		if b.Tool.Name != "artifact_write" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		done := make(chan string, 1)
		go func() {
			s, _ := b.Func(ctx, []byte(`{"slug":"secret","title":"do not save","html":"<p>x</p>"}`))
			done <- s
		}()
		for len(e.Approvals.ListPending()) == 0 && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		pending := e.Approvals.ListPending()
		if len(pending) != 1 {
			t.Fatal("no approval")
		}
		e.Approvals.Resolve(pending[0].ID, false)
		if !strings.Contains(<-done, "not approved") {
			t.Fatal("denial lost")
		}
		if _, err := e.Artifacts.Get("secret"); err == nil {
			t.Fatal("saved after denial")
		}
		return
	}
	t.Fatal("reviewed tool missing")
}
