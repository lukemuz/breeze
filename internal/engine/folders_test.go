package engine

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/chats"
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
	if _, err = os.Stat(filepath.Join(e.Shelf.Root, "Lisbon trip", "Itinerary.md")); err != nil {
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
	// A chat without a folder finds everything the user shared.
	general, err := e.CreateThread(ctx, "General")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.libraryLookup(general.ID, "notebook_search", lookup{}); err != nil || !strings.Contains(got, n.ID) {
		t.Fatal(got, err)
	}
	if _, err := e.SaveFolder(projects.Project{Name: "Porto", Title: "Porto"}, true); err != nil {
		t.Fatal(err)
	}
	other, err := e.CreateInFolder(ctx, "Porto", "Other")
	if err != nil {
		t.Fatal(err)
	}
	about, err := e.Memory.Remember("Hates mornings", "")
	if err != nil || about.ID == "" {
		t.Fatal(err)
	}
	p.turns = []luft.ProviderResponse{say("Hi")}
	if _, err = e.SendMessage(ctx, other.ID, "Hello"); err != nil {
		t.Fatal(err)
	}
	if sys := p.systems[len(p.systems)-1]; !strings.Contains(sys, "Hates mornings") || strings.Contains(sys, decision.Body) {
		t.Fatal("About me belongs in every chat, and a folder's context only there")
	}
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
	if _, err = e.SendChatRequest(ctx, req); err != nil || len(model.seen) != 1 || !strings.Contains(sentText(model.seen[0]), "version two") {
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
	if _, err := e.SaveFolder(projects.Project{Name: "Work", Title: "Work"}, true); err != nil {
		t.Fatal(err)
	}
	other, err := e.CreateInFolder(ctx, "Work", "")
	if err != nil {
		t.Fatal(err)
	}
	art, err := e.Artifacts.Get("trip")
	if err != nil || e.artifactIn(other.ID, art.Meta) || e.artifactIn(other.ID, artifacts.Meta{Chat: "missing"}) {
		t.Fatal("another folder reached the archived artifact", err)
	}
	fresh, err := e.CreateInFolder(ctx, "Trip", "")
	if err != nil || !e.artifactIn(fresh.ID, art.Meta) {
		t.Fatal("lost artifact in Trip", err)
	}
}

func TestChatsChangeFolders(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	for _, name := range []string{"Trip", "Work"} {
		if _, err := e.SaveFolder(projects.Project{Name: name, Title: name}, true); err != nil {
			t.Fatal(err)
		}
	}
	shop := t.TempDir()
	if _, err := e.SaveFolder(projects.Project{Name: "shop", Title: "shop", Root: shop}, true); err != nil {
		t.Fatal(err)
	}
	c, err := e.CreateInFolder(ctx, "Trip", "")
	if err != nil {
		t.Fatal(err)
	}
	move := func(folder string) chats.Chat {
		t.Helper()
		if err := e.SetAuto(ctx, c.ID, true); err != nil {
			t.Fatal(err)
		}
		if err := e.changeChat(ctx, c.ID, func(c *chats.Chat) error {
			c.Allowed = []string{editAccess, "calendar"}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := e.FileChat(ctx, c.ID, folder); err != nil {
			t.Fatal(folder, err)
		}
		got := getChat(t, e, c.ID)
		if got.Folder != folder || got.Auto || !slices.Equal(got.Allowed, []string{"calendar"}) {
			t.Fatalf("wrong folder, or its permission followed to %q: %+v", folder, got.Options)
		}
		return got
	}
	for _, folder := range []string{"Work", "", "Trip"} {
		if move(folder).Moved {
			t.Fatal("an empty chat has nothing to correct")
		}
	}

	// A conversation can move too. What it made in a folder stays there.
	if err := e.appendToChat(ctx, c.ID, luft.NewUserMessage("Book a hotel")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Artifacts.Put(artifacts.Meta{Slug: "map", Title: "Map", Chat: c.ID}, "map"); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"shop", "Work", "", "shop"} {
		if !move(folder).Moved {
			t.Fatal("the model is not told")
		}
	}
	if art, err := e.Artifacts.Get("map"); err != nil || art.Folder != "Trip" {
		t.Fatal("a page left its folder", art.Folder, err)
	}
	if e.place(c.ID) != "shop" {
		t.Fatal("does not work in the folder it was put in", e.place(c.ID))
	}
	if got := e.placeNotice(&chatTurn{place: "shop"}, true, nil); !strings.Contains(got, "shop") {
		t.Fatal(got)
	}

	// Choosing a folder also ends work in one the chat picked up itself.
	if err := e.changeChat(ctx, c.ID, func(c *chats.Chat) error {
		c.Folder, c.Place = "Trip", "shop"
		setPlace(c, "shop", chats.Access{Auto: true})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.FileChat(ctx, c.ID, "Trip"); err != nil {
		t.Fatal(err)
	}
	if got := getChat(t, e, c.ID); got.Place != "" || len(got.Places) != 0 || e.place(c.ID) != "" {
		t.Fatalf("%+v", got.Options)
	}

	// A separate copy belongs to its project.
	if err := e.changeChat(ctx, c.ID, func(c *chats.Chat) error {
		c.Task = &chats.Task{Copy: "abc"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if e.FileChat(ctx, c.ID, "Work") == nil {
		t.Fatal("moved a task away from its copy")
	}
}

func TestExistingFolderPaths(t *testing.T) {
	e := newTestEngine(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, "git_repos")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	p, err := e.SaveFolder(projects.Project{Name: "Repos", Title: "My repos", Root: "~/git_repos"}, true)
	if err != nil {
		t.Fatal(err)
	}
	canonical, _ := filepath.EvalSymlinks(dir)
	if got, err := e.FolderPath(p.Name, true); err != nil || got != canonical {
		t.Fatal(got, err)
	}
	for _, name := range []string{"", p.Name} {
		if got, err := e.FolderPath(name, false); err != nil || got != e.Notebook.Folder(name) {
			t.Fatal(got, err)
		}
	}
	if list, err := os.ReadDir(dir); err != nil || len(list) != 0 {
		t.Fatal("changed the linked directory", list, err)
	}
	if _, err := e.FolderPath(dir, false); err == nil {
		t.Fatal("accepted an arbitrary directory")
	}
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.FolderPath(p.Name, true); err == nil {
		t.Fatal("accepted a missing link")
	}
}

func TestWorkInOneProject(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	root := t.TempDir()
	for _, rel := range []string{"team/alpha", "team/beta", "other", ".hidden", "node_modules"} {
		if err := os.MkdirAll(filepath.Join(root, rel), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "team/alpha/README.md"), []byte("alpha"), 0600); err != nil {
		t.Fatal(err)
	}
	parent, err := e.SaveFolder(projects.Project{Name: "Projects", Title: "Projects", Root: root}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", "..", "/tmp", "team/../other", ".hidden", "node_modules", "team/alpha/README.md"} {
		if _, err := e.WorkInFolder(parent.Name, path); err == nil {
			t.Fatal("invalid path", path)
		}
	}
	alpha, err := e.WorkInFolder(parent.Name, "team/alpha")
	if err != nil {
		t.Fatal(err)
	}
	team, err := e.Projects.Get(alpha.Parent)
	if err != nil || team.Parent != parent.Name || team.Title != "team" {
		t.Fatal(team, err)
	}
	if all, err := e.ProjectList(); err != nil || len(all) != 3 {
		t.Fatal("unexpected sibling", all, err)
	}
	if _, err := e.Preview(alpha.Name, "../beta"); err == nil {
		t.Fatal("escaped child scope")
	}
	if v, err := e.Preview(alpha.Name, "README.md"); err != nil || v.Text != "alpha" {
		t.Fatal(v, err)
	}
	alpha.Closed = true
	alpha.Title = "Application"
	if _, err = e.SaveFolder(alpha, true); err != nil {
		t.Fatal(err)
	}
	again, err := e.WorkInFolder(team.Name, "alpha")
	if err != nil || again.ID != alpha.ID || again.Closed || again.Title != "Application" {
		t.Fatal(again, err)
	}
	chat, err := e.CreateInFolder(ctx, alpha.Name, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = e.appendToChat(ctx, chat.ID, luft.NewUserMessage("my project")); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Artifacts.Put(artifacts.Meta{Slug: "project", Chat: chat.ID}, "page"); err != nil {
		t.Fatal(err)
	}
	c, _ := e.Chats.Get(ctx, chat.ID)
	if e.DeleteThread(ctx, chat.ID, "stale") == nil {
		t.Fatal("accepted stale deletion")
	}
	if err = e.DeleteThread(ctx, chat.ID, c.Head); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Chats.Get(ctx, chat.ID); !errors.Is(err, ErrSession) {
		t.Fatal("chat still present")
	}
	art, err := e.Artifacts.Get("project")
	if err != nil || art.Chat != "" || art.Folder != alpha.Name || !e.artifactIn(MainSession, art.Meta) {
		t.Fatal("lost artifact scope", err)
	}
	parent.Root = ""
	if _, err = e.SaveFolder(parent, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Preview(alpha.Name, "README.md"); err == nil {
		t.Fatal("access survived parent unlink")
	}
}

func TestFolderMarkdownEditToggleAndFiles(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	root, _ := repo(t, e, map[string]string{
		"README.md":  "# Plan\n- [ ] Ship feature\n- [x] Done item\n",
		"src/app.go": "package app\n",
		".env":       "SECRET=1\n",
		".gitignore": "ignored.log\n",
	})
	put(t, filepath.Join(root, "ignored.log"), "noise\n")

	p, err := e.Preview("demo", "README.md")
	if err != nil || len(p.Tasks) != 2 || p.Tasks[0].Done || !p.Tasks[1].Done {
		t.Fatalf("unexpected markdown preview: %+v %v", p, err)
	}
	// Toggling a checkbox writes cleanly with zero Breeze metadata header.
	toggled, err := e.ToggleFolderTask(ctx, "demo", "README.md", p.Revision, p.Tasks[0].Line, true)
	if err != nil || len(toggled.Tasks) != 2 || !toggled.Tasks[0].Done {
		t.Fatalf("toggle failed: %+v %v", toggled, err)
	}
	disk := got(t, filepath.Join(root, "README.md"))
	if strings.Contains(disk, "<!-- breeze") || !strings.Contains(disk, "- [x] Ship feature") {
		t.Fatalf("unexpected file on disk: %q", disk)
	}
	// Stale revision fails with conflict.
	if _, err := e.SaveFolderFile(ctx, "demo", "README.md", p.Revision, "overwrite"); !errors.Is(err, notebook.ErrConflict) {
		t.Fatalf("expected conflict on stale revision, got %v", err)
	}
	// Direct save updates file cleanly.
	saved, err := e.SaveFolderFile(ctx, "demo", "README.md", toggled.Revision, "# Plan\nUpdated text\n")
	if err != nil || saved.Text != "# Plan\nUpdated text\n" || got(t, filepath.Join(root, "README.md")) != "# Plan\nUpdated text\n" {
		t.Fatalf("save failed: %+v %v", saved, err)
	}
	// Private and hidden files are refused.
	if _, err := e.SaveFolderFile(ctx, "demo", ".env", "any", "x"); err == nil {
		t.Fatal("allowed writing private .env")
	}

	// FolderFiles lists visible repo files (excluding .env, .gitignore, ignored.log).
	files, err := e.FolderFiles(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(files, ",") != "README.md,src/app.go" {
		t.Fatalf("unexpected repo file list: %v", files)
	}

	// Also works in a non-Git linked folder.
	plain := linkFolder(t, e, "Plain", map[string]string{"notes.md": "hello\n", "sub/a.txt": "a\n", ".hidden": "x\n"})
	_ = plain
	plainFiles, err := e.FolderFiles(ctx, "plain")
	if err != nil || strings.Join(plainFiles, ",") != "notes.md,sub/a.txt" {
		t.Fatalf("unexpected plain folder file list: %v %v", plainFiles, err)
	}

	// A general chat can discuss a linked file or subfolder note without leaving its conversation.
	model := &replyProvider{}
	e.SetCustomProvider(model)
	dest := e.ChatModel(ctx, MainSession).ModelChoice
	if _, err := e.SendChatRequest(ctx, ChatRequest{
		SessionID: MainSession,
		Text:      "Check README",
		Work:      &Work{Folder: "demo", File: "README.md", Revision: saved.Revision, Destination: dest},
	}); err != nil {
		t.Fatalf("general chat failed to attach linked file: %v", err)
	}
	if len(model.seen) != 1 || !strings.Contains(sentText(model.seen[0]), "Updated text") {
		t.Fatalf("linked file text missing from general chat request")
	}
	if _, err := e.SaveFolder(projects.Project{Name: "Trip", Title: "Trip"}, true); err != nil {
		t.Fatal(err)
	}
	tripNote, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Project: "Trip", Title: "Packing", Access: "general"}, Body: "Sunscreen"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.SendChatRequest(ctx, ChatRequest{
		SessionID: MainSession,
		Text:      "What is in Packing?",
		Work:      &Work{Folder: "Trip", Note: tripNote.ID, Revision: tripNote.Revision, Destination: dest},
	}); err != nil {
		t.Fatalf("general chat failed to attach subfolder note: %v", err)
	}
}
