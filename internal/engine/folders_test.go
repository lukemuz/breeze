package engine

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/luft"
)

func TestLisbonHandoff(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	_, err := e.SaveFolder(projects.Project{Name: "Lisbon", Title: "Lisbon trip"}, true)
	if err != nil {
		t.Fatal(err)
	}
	p := &scriptedProvider{turns: []luft.ProviderResponse{
		call(saveTool, "create", args{"title": "Itinerary", "text": "Friday at 7\nSaturday museum"}), say("Saved the plan"),
	}}
	e.SetCustomProvider(p)
	if _, err = e.SendMessage(ctx, MainSession, "Plan the trip"); err != nil {
		t.Fatal(err)
	}
	n := onlyNote(t, e)
	if err = e.FileChat(ctx, MainSession, "Lisbon"); err != nil {
		t.Fatal(err)
	}
	n = onlyNote(t, e)
	if n.Project != "Lisbon" {
		t.Fatal("did not file document")
	}
	if _, err = os.Stat(filepath.Join(e.Notebook.Folder("Lisbon"), n.ID+".md")); err != nil {
		t.Fatal(err)
	}
	n.Body = "Friday at 6\nSaturday museum"
	n.Editor = ""
	n, err = e.Notebook.Save(n)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Project: "Lisbon", Title: "Preferences", Access: "always"}, Body: "Keep mornings free"})
	if err != nil {
		t.Fatal(err)
	}
	e.Artifacts.Put(artifacts.Meta{Slug: "secret", Title: "Unrelated private title"}, "body")
	m := ModelChoice{Provider: config.ProviderLocal, Model: e.Settings.Get().LocalModel}
	if err = e.SetChatModel(ctx, MainSession, m); err != nil {
		t.Fatal(err)
	}
	p.turns = []luft.ProviderResponse{call(saveTool, "move", args{"id": n.ID, "before": "Saturday museum", "text": "Sunday afternoon museum"}), say("Moved")}
	w := &Work{Note: n.ID, Revision: n.Revision, Folder: n.Project, Destination: m}
	req := ChatRequest{Text: "Move the museum to Sunday", Work: w}
	if _, err = e.SendChatRequest(ctx, req); err == nil || len(p.turns) != 2 {
		t.Fatal("sent before consent", err)
	}
	w.Shared = true
	if _, err = e.SendChatRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	if sys := p.systems[len(p.systems)-1]; !strings.Contains(sys, n.Body) || !strings.Contains(sys, decision.Body) || strings.Contains(sys, "Unrelated private title") {
		t.Fatal("wrong context")
	}
	changed, err := e.Notebook.Get(n.ID)
	if err != nil || changed.Body != "Friday at 6\nSunday afternoon museum" {
		t.Fatal(changed.Body, err)
	}
	if _, err = e.SendChatRequest(ctx, req); !errors.Is(err, notebook.ErrConflict) {
		t.Fatal("stale view accepted", err)
	}
	path := storedMessages(t, e, MainSession)
	if len(path[len(path)-1].Saved) != 1 {
		t.Fatal("missing receipt")
	}
	if err = e.UndoSave(ctx, MainSession, path[len(path)-1].Saved[0].ID); err != nil {
		t.Fatal(err)
	}
	restored, _ := e.Notebook.Get(n.ID)
	if restored.Body != n.Body {
		t.Fatal("lost Friday edit")
	}
	fresh, err := e.CreateInFolder(ctx, "Lisbon", "")
	if err != nil {
		t.Fatal(err)
	}
	p.turns = []luft.ProviderResponse{say("Afternoons only")}
	if _, err = e.SendMessage(ctx, fresh.ID, "What did we decide?"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.systems[len(p.systems)-1], decision.Body) {
		t.Fatal("no context in new chat")
	}
	other, _ := e.CreateThread(ctx, "Other")
	ts := e.buildChatToolset(other.ID, e.Settings.Get()).Dispatch()
	if _, err = ts["notebook_read"](ctx, []byte(`{"id":"`+n.ID+`"}`)); err == nil {
		t.Fatal("read across folders")
	}
	if _, err = e.saveNote(ctx, other.ID, noteEdit{ID: n.ID, Text: "x"}); err == nil {
		t.Fatal("wrote across folders")
	}
	for name, input := range map[string]string{"conversation_search": `{"query":"museum"}`, "notebook_search": "{}", "project_search": "{}"} {
		got, err := ts[name](ctx, []byte(input))
		if err != nil || strings.Contains(got, "Lisbon") || strings.Contains(got, "museum") || strings.Contains(got, n.ID) {
			t.Fatal(name, got, err)
		}
	}
}

func TestExternalFileReview(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	root := t.TempDir()
	p := projects.Project{Title: "Code", Name: "Code", Root: root}
	if _, err := e.SaveFolder(p, false); err == nil {
		t.Fatal("phone set a root")
	}
	for _, dir := range []string{e.DataDir, filepath.Dir(e.DataDir), e.Notebook.Folder("")} {
		if _, err := e.SaveFolder(projects.Project{Name: "bad", Title: "bad", Root: dir}, true); err == nil {
			t.Fatal("linked data storage")
		}
	}
	p, err := e.SaveFolder(p, true)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "demo.go")
	if err = os.WriteFile(file, []byte("version one"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(e.DataDir, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../data", "link", "link/settings.json", ".git/config", "/etc/passwd", "a/../demo.go"} {
		if _, err := e.Preview(p.Name, path); err == nil {
			t.Fatal(path)
		}
	}
	v, err := e.Preview(p.Name, "demo.go")
	if err != nil {
		t.Fatal(err)
	}
	session, err := e.CreateInFolder(ctx, p.Name, "")
	if err != nil {
		t.Fatal(err)
	}
	model := &replyProvider{}
	e.SetCustomProvider(model)
	w := &Work{File: "demo.go", Folder: p.Name, Revision: v.Revision, Destination: e.ChatModel(ctx, session.ID).ModelChoice}
	req := ChatRequest{Text: "Review", SessionID: session.ID, Work: w}
	if _, err = e.SendChatRequest(ctx, req); err == nil {
		t.Fatal("shared without consent")
	}
	w.Shared = true
	if err = os.WriteFile(file, []byte("version two"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = e.SendChatRequest(ctx, req); err == nil || len(model.seen) != 0 {
		t.Fatal("file changed after review")
	}
	v, err = e.Preview(p.Name, "demo.go")
	if err != nil {
		t.Fatal(err)
	}
	w.Revision = v.Revision
	if _, err = e.SendChatRequest(ctx, req); err != nil || len(model.seen) != 1 || !strings.Contains(model.seen[0].System, "version two") {
		t.Fatal("missing current text", err)
	}
	p.Root = ""
	if _, err = e.SaveFolder(p, true); err != nil {
		t.Fatal(err)
	}
	if _, err = e.SendChatRequest(ctx, req); err == nil {
		t.Fatal("stale grant")
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 2 {
		t.Fatal("wrote into linked folder")
	}
}

func TestLinkedChanges(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git not installed")
	}
	e := newTestEngine(t)
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}
		if err := cmd.Run(); err != nil {
			t.Fatal(args, err)
		}
	}
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "demo.txt"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	write("Hello\nWorld\n")
	run("add", "demo.txt")
	run("-c", "user.name=Example", "-c", "user.email=test@example.invalid", "commit", "-qm", "Initial")
	if _, err := e.SaveFolder(projects.Project{Name: "Test", Title: "Test", Root: dir}, true); err != nil {
		t.Fatal(err)
	}
	write("Hello\nBreeze\n")
	v, err := e.Changes(t.Context(), "Test", "demo.txt")
	if err != nil || !strings.Contains(v.Diff, "-World\n+Breeze") {
		t.Fatal(v, err)
	}
	write("Hello again\n")
	v2, err := e.Changes(t.Context(), "Test", "demo.txt")
	if err != nil || v2.Revision == v.Revision {
		t.Fatal("unchanged revision", err)
	}
}
func TestFollowKeepsDestination(t *testing.T) {
	e := newTestEngine(t)
	p := &scriptedProvider{turns: []luft.ProviderResponse{
		call("follow_up", "f", map[string]any{"what": "Watch fares", "next": "6h", "asked": true}), say("Watching"), say("New fares"),
	}}
	e.SetCustomProvider(p)
	ctx := t.Context()
	c, err := e.CreateThread(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	model := e.ChatModel(ctx, c.ID).ModelChoice
	if _, err := e.SendMessage(ctx, c.ID, "Watch fares"); err != nil {
		t.Fatal(err)
	}
	if err = e.SetChatModel(ctx, c.ID, ModelChoice{Provider: config.ProviderLocal}); err != nil {
		t.Fatal(err)
	}
	e.tickAt(time.Now().Add(7 * time.Hour))
	path := storedMessages(t, e, c.ID)
	last := path[len(path)-1]
	if last.Text != "New fares" || last.Model == nil || *last.Model != model {
		t.Fatal("check changed model", last.Model, last.Text)
	}
}

func TestArchivedArtifactStaysInFolder(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	if _, err := e.SaveFolder(projects.Project{Name: "Trip", Title: "Trip"}, true); err != nil {
		t.Fatal(err)
	}
	if err := e.appendToChat(ctx, MainSession, luft.NewUserMessage("Make a map")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Artifacts.Put(artifacts.Meta{Slug: "trip", Title: "Map", Chat: MainSession}, "map"); err != nil {
		t.Fatal(err)
	}
	if err := e.FileChat(ctx, MainSession, "Trip"); err != nil {
		t.Fatal(err)
	}
	if err := e.ArchiveThread(ctx, MainSession); err != nil {
		t.Fatal(err)
	}
	art, err := e.Artifacts.Get("trip")
	if err != nil || e.artifactIn(MainSession, art.Chat) || e.artifactIn(MainSession, "missing") {
		t.Fatal("new default chat inherited the archived artifact", err)
	}
	fresh, err := e.CreateInFolder(ctx, "Trip", "")
	if err != nil || !e.artifactIn(fresh.ID, art.Chat) {
		t.Fatal("lost artifact in Trip", err)
	}
}
