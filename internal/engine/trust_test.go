package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

type reportProvider struct{ report goals.Report }

func (p reportProvider) Call(_ context.Context, _ luft.ProviderRequest) (luft.ProviderResponse, error) {
	input, _ := json.Marshal(p.report)
	return luft.ProviderResponse{Content: []luft.ContentBlock{{Type: luft.TypeToolUse, ID: "test", Name: "goal_report", Input: input}}, StopReason: "tool_use"}, nil
}
func (p reportProvider) Stream(ctx context.Context, r luft.ProviderRequest, _ func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	return p.Call(ctx, r)
}

type response struct {
	status int
	body   string
}

func (r response) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: r.status, Request: req, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader(r.body))}, nil
}
func runGoal(t *testing.T, e *Engine, g goals.Goal) goals.Goal {
	t.Helper()
	if g.ID == "" {
		var err error
		g, err = e.Goals.Create(g)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Runner.RunNow(g.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	e.Runner.Wait()
	saved, err := e.Goals.Get(g.ID)
	if err != nil || saved.LastRun == nil {
		t.Fatalf("no run: %+v %v", saved, err)
	}
	return saved
}

func TestSourceRequiredAndDeduplicated(t *testing.T) {
	e := newTestEngine(t)
	e.SetCustomProvider(reportProvider{goals.Report{Outcome: goals.OutcomeProgress, Summary: "New!"}})
	g := goals.Goal{Objective: "Watch a page", Tools: []string{goals.ToolWeb}}
	skipped := runGoal(t, e, g)
	if skipped.LastRun.Outcome != goals.OutcomeError || !strings.Contains(skipped.LastRun.Error, "unverified") {
		t.Fatalf("unverified report %+v", skipped.LastRun)
	}
	g.Source = "https://example.org/a"
	e.WebTransport = response{503, "unavailable"}
	failed := runGoal(t, e, g)
	if failed.LastVerified != nil || failed.LastRun.Outcome != goals.OutcomeError || len(failed.LastRun.Evidence) != 1 || failed.LastRun.Evidence[0].Error == "" {
		t.Fatalf("failed check %+v", failed.LastRun)
	}
	e.WebTransport = response{200, "edition one"}
	checked := runGoal(t, e, failed)
	if checked.LastVerified == nil || len(checked.LastRun.Evidence) != 1 || checked.LastRun.Evidence[0].Preview != "edition one" || !checked.LastRun.Surfaced {
		t.Fatalf("missing evidence %+v", checked.LastRun)
	}
	e.SetCustomProvider(reportProvider{goals.Report{Outcome: goals.OutcomeProgress, Summary: "Changed wording"}})
	e.WebTransport = response{200, "edition  one\n"}
	repeat := runGoal(t, e, checked)
	if repeat.LastRun.Surfaced {
		t.Fatal("paraphrase was surfaced")
	}
	e.WebTransport = response{200, "edition two"}
	if !runGoal(t, e, repeat).LastRun.Surfaced {
		t.Fatal("missed change")
	}
}

func TestWatchDoesNotNeedModel(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	e := newTestEngine(t)
	g := goals.Goal{Objective: "Watch releases", Profile: "watch", Source: "https://api.github.com/repos/example/test/releases/latest", Tools: []string{goals.ToolWeb}, Budget: goals.Budget{MaxRunsPerDay: 3}}
	for i, tag := range []string{"v1", "v1", "v2"} {
		e.WebTransport = response{200, fmt.Sprintf(`{"tag_name":"%s","download_count":%d}`, tag, i)}
		g = runGoal(t, e, g)
		if g.LastRun.Surfaced != (i != 1) || g.LastRun.Outcome == goals.OutcomeError || g.LastRun.Model != "change monitor" || g.LastRun.Evidence[0].Preview != tag {
			t.Fatalf("iteration %d: %+v", i, g.LastRun)
		}
	}
	if err := e.Runner.RunNow(g.ID, "manual"); err == nil {
		t.Fatal("manual run exceeded daily limit")
	}
	e.WebTransport = response{200, strings.Repeat("a", 210000)}
	truncated := runGoal(t, e, goals.Goal{Objective: "Monitor", Profile: "watch", Source: "https://example.org", Tools: g.Tools})
	if truncated.LastRun.Outcome != goals.OutcomeError || truncated.LastVerified != nil {
		t.Fatal("truncated response treated as verified")
	}
}

func TestScopedAccessAndAsyncChat(t *testing.T) {
	e := newTestEngine(t)
	_, _ = e.Memory.Remember("unrelated-memory", "")
	n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Confidential"}, Body: "my private body"})
	if err != nil {
		t.Fatal(err)
	}
	g := goals.Goal{Objective: "Work on this", NoteID: n.ID}
	if e.ValidateGoal(g) == nil || strings.Contains(e.goalSystemPrompt(g), "unrelated-memory") || strings.Contains(e.chatPrompt(), n.Body) {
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
	if e.ValidateGoal(g) == nil {
		t.Fatal("allowed general profile")
	}
	if _, err = e.CreateThread(ctx, "", n.ID); err == nil {
		t.Fatal("attached a local-only note")
	}
	g.Profile = "local"
	if err = e.ValidateGoal(g); err != nil {
		t.Fatal(err)
	}
	g.Tools = []string{goals.ToolWeb}
	if e.ValidateGoal(g) == nil {
		t.Fatal("local granted web")
	}
	g.Tools = nil
	_, _ = e.Settings.Update(func(s *config.Settings) { s.LocalBaseURL = "https://example.org" })
	if e.ValidateGoal(g) == nil {
		t.Fatal("nonlocal endpoint")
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

func proposedNote(t *testing.T) (*Engine, notebook.Note, goals.Goal) {
	t.Helper()
	e := newTestEngine(t)
	n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Project", Access: "selected"}, Body: "Original"})
	if err != nil {
		t.Fatal(err)
	}
	e.SetCustomProvider(reportProvider{goals.Report{Outcome: goals.OutcomeProgress, Summary: "Add a decision", Action: "append_note", Input: "Decision\n- [ ] Example"}})
	g := runGoal(t, e, goals.Goal{Objective: "Record decisions", NoteID: n.ID})
	if g.Status != goals.StatusWaiting || g.Action == nil || g.Action.State != "pending" {
		t.Fatalf("no proposal %+v", g.LastRun)
	}
	if err := e.Runner.RunNow(g.ID, "manual"); err == nil {
		t.Fatal("ran while pending")
	}
	saved, _ := e.Notebook.Get(n.ID)
	if saved.Body != n.Body {
		t.Fatal("changed before approval")
	}
	return e, n, g
}

func TestDurableApprovalSingleClaim(t *testing.T) {
	e, n, g := proposedNote(t)
	reopened, err := New(e.DataDir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reopened.SetCustomProvider(reportProvider{goals.Report{Outcome: goals.OutcomeProgress, Summary: "Repeat", Action: "append_note", Input: g.Action.Input}})
	var wg sync.WaitGroup
	var won atomic.Int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if reopened.ResolveAction(g.ID, g.Action.ID, true, "") == nil {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	reopened.Runner.Wait()
	saved, _ := reopened.Notebook.Get(n.ID)
	after, _ := reopened.Goals.Get(g.ID)
	if won.Load() != 1 || strings.Count(saved.Body, "Decision") != 1 || len(saved.Tasks) != 0 || after.Status != goals.StatusActive || after.Action.State != "done" || after.LastRun.Surfaced {
		t.Fatalf("claims %d saved %+v goal %+v", won.Load(), saved, after)
	}
	runs, err := reopened.Goals.Runs(g.ID, 10)
	if err != nil || len(runs) != 3 {
		t.Fatalf("wanted proposal, result, followup: %+v %v", runs, err)
	}
}
func TestStaleAndInterruptedActions(t *testing.T) {
	e, n, g := proposedNote(t)
	n.Body = "External edit"
	if _, err := e.Notebook.Save(n); err != nil {
		t.Fatal(err)
	}
	if err := e.ResolveAction(g.ID, g.Action.ID, true, ""); err == nil {
		t.Fatal("accepted stale proposal")
	}
	after, _ := e.Goals.Get(g.ID)
	if after.Status != goals.StatusPaused || after.Action.State != "failed" {
		t.Fatal(after)
	}
	saved, _ := e.Notebook.Get(n.ID)
	if saved.Body != n.Body {
		t.Fatal("clobbered user edits")
	}
	_, err := e.Goals.Update(g.ID, func(g *goals.Goal) error { g.Status = goals.StatusWorking; g.Action.State = "running"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := New(e.DataDir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	after, _ = reopened.Goals.Get(g.ID)
	if after.Status != goals.StatusPaused || after.Action.State != "interrupted" {
		t.Fatal("interrupted action could be replayed")
	}
}
func TestDeniedActionIsNotRepeated(t *testing.T) {
	e, n, g := proposedNote(t)
	if err := e.ResolveAction(g.ID, g.Action.ID, false, "skip"); err != nil {
		t.Fatal(err)
	}
	e.Runner.Wait()
	saved, _ := e.Notebook.Get(n.ID)
	after, _ := e.Goals.Get(g.ID)
	if saved.Body != n.Body || after.Status != goals.StatusActive || after.Action.State != "denied" || after.Action.Result != "skip" {
		t.Fatalf("denial %+v", after)
	}
}

func TestReviewedAppUpdate(t *testing.T) {
	for _, stale := range []bool{false, true} {
		e := newTestEngine(t)
		e.SetCustomProvider(reportProvider{goals.Report{Outcome: goals.OutcomeProgress, Summary: "Update score", Action: "update_app", Input: `{"score":2}`}})
		g := runGoal(t, e, goals.Goal{Objective: "Record score", App: "focus-board"})
		if g.Status != goals.StatusWaiting || g.Action == nil || g.Action.Before != "{}" {
			t.Fatalf("missing preview %+v", g.LastRun)
		}
		if stale {
			if err := e.Artifacts.PutData(g.App, []byte(`{"score":3}`)); err != nil {
				t.Fatal(err)
			}
		}
		err := e.ResolveAction(g.ID, g.Action.ID, true, "")
		if stale != (err != nil) {
			t.Fatalf("stale %v err %v", stale, err)
		}
		e.Runner.Wait()
		raw, err := e.Artifacts.GetData(g.App)
		if err != nil {
			t.Fatal(err)
		}
		if stale && string(raw) != `{"score":3}` || !stale && string(raw) != g.Action.Input {
			t.Fatalf("wrong data %s", raw)
		}
		if err := e.Artifacts.Undo(g.App, "data"); err != nil {
			t.Fatal(err)
		}
		raw, _ = e.Artifacts.GetData(g.App)
		if string(raw) != "{}" {
			t.Fatal("app did not revert")
		}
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

type recordingProvider struct{ request string }

func (p *recordingProvider) Call(ctx context.Context, r luft.ProviderRequest) (luft.ProviderResponse, error) {
	p.request = fmt.Sprintf("%+v", r)
	return reportProvider{goals.Report{Outcome: goals.OutcomeProgress, Summary: "Review", Action: "add_task", Input: "Check quote"}}.Call(ctx, r)
}
func (p *recordingProvider) Stream(ctx context.Context, r luft.ProviderRequest, _ func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	return p.Call(ctx, r)
}
func TestPassageScope(t *testing.T) {
	e := newTestEngine(t)
	p := &recordingProvider{}
	e.SetCustomProvider(p)
	n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "HiddenTitle", Access: "selected"}, Body: "HiddenStart\nOnly share this\nHiddenEnd"})
	if err != nil {
		t.Fatal(err)
	}
	g := goals.Goal{Objective: "Compare", NoteID: n.ID}
	if e.SelectPassage(&g, "wrong") == nil {
		t.Fatal("accepted nonexistent passage")
	}
	if err = e.SelectPassage(&g, "Only share this"); err != nil {
		t.Fatal(err)
	}
	g = runGoal(t, e, g)
	if !strings.Contains(p.request, "Only share this") || strings.Contains(p.request, "Hidden") {
		t.Fatalf("scope failure %s", p.request)
	}
	if err = e.ResolveAction(g.ID, g.Action.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	e.Runner.Wait()
	saved, _ := e.Notebook.Get(n.ID)
	if !strings.HasPrefix(saved.Body, n.Body) || len(saved.Tasks) != 1 || strings.Contains(p.request, "Hidden") {
		t.Fatal("lost context boundary after approval")
	}
	saved.Body = strings.ReplaceAll(saved.Body, "Only share this", "Changed")
	saved, err = e.Notebook.Save(saved)
	if err != nil || e.ValidateGoal(g) == nil {
		t.Fatal("changed selection should block the goal")
	}
	saved.Access = "private"
	saved.Body = n.Body
	if _, err = e.Notebook.Save(saved); err != nil || e.ValidateGoal(g) == nil {
		t.Fatal("revocation failed")
	}
}
