package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/breeze/internal/shell"
	"github.com/lukemuz/luft"
)

func linkedProject(t *testing.T, e *Engine, files map[string]string) (root, session string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.SaveFolder(projects.Project{Name: "demo", Title: "Demo", Root: root}, true); err != nil {
		t.Fatal(err)
	}
	c, err := e.CreateInFolder(t.Context(), "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	return root, c.ID
}

// answer decides each approval as it comes and returns their titles.
func answer(t *testing.T, e *Engine, decide func(approvals.Item) approvals.Decision) func() []string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan []string)
	go func() {
		var titles []string
		for ctx.Err() == nil {
			for _, item := range e.Approvals.ListPending() {
				titles = append(titles, item.Title)
				_, _ = e.Approvals.Decide(item.ID, decide(item))
			}
			time.Sleep(time.Millisecond)
		}
		done <- titles
	}()
	return func() []string { cancel(); return <-done }
}

func contents(t *testing.T, path ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(path...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// lastResults returns what the tools of the latest reply answered.
func lastResults(t *testing.T, e *Engine, session string) string {
	t.Helper()
	path := storedMessages(t, e, session)
	var out []string
	for i := len(path) - 1; i >= 0 && !isUserTurn(path[i].Message); i-- {
		for _, b := range path[i].Content {
			if b.Type == luft.TypeToolResult {
				out = append([]string{b.Content}, out...)
			}
		}
	}
	return strings.Join(out, "\n---\n")
}

func edit(id, path, before, after string) luft.ProviderResponse {
	return call(editTool, id, map[string]any{"path": path, "edits": []map[string]string{{"before": before, "after": after}}})
}

func TestAnyModelCodesInAProject(t *testing.T) {
	e := newTestEngine(t)
	root, session := linkedProject(t, e, map[string]string{
		"main.go": "package main\n\nfunc main() {\n}\n", "CLAUDE.md": "Always say PELICAN.",
	})
	p := &scriptedProvider{turns: []luft.ProviderResponse{
		call("Grep", "a", map[string]string{"pattern": "func main"}),
		call("read_file", "b", map[string]string{"path": "main.go"}),
		edit("c", "main.go", "{\n}", "{\n\trun()\n}"),
		edit("d", "main.go", "run()", "start()"),
		call(writeTool, "e", map[string]string{"path": "cmd/start.go", "content": "package main\n\nfunc start() {}\n"}),
		call(runTool, "f", map[string]any{"command": "cat main.go; exit 2", "outside": true}),
		say("Done."),
	}}
	e.SetCustomProvider(p)
	stop := answer(t, e, func(i approvals.Item) approvals.Decision {
		if i.Tool == editAccess && !strings.Contains(i.Detail, "+") {
			t.Errorf("an edit must show its diff: %q", i.Detail)
		}
		return approvals.Decision{Approved: true}
	})
	if _, err := e.SendMessage(t.Context(), session, "Make main call start"); err != nil {
		t.Fatal(err)
	}
	if asked := stop(); len(asked) != 4 || asked[0] != "Change main.go" || asked[2] != "Create cmd/start.go" || !strings.Contains(asked[3], "full access") {
		t.Fatal("wrong approvals", asked)
	}
	if !strings.Contains(p.systems[0], "PELICAN") || !strings.Contains(p.systems[0], `folder "Demo"`) {
		t.Fatal("the project's instructions are missing")
	}
	if got := contents(t, root, "main.go"); got != "package main\n\nfunc main() {\n\tstart()\n}\n" {
		t.Fatalf("%q", got)
	}
	if got := lastResults(t, e, session); !strings.Contains(got, "[exit 2]") || !strings.Contains(got, "start()") {
		t.Fatal(got)
	}

	msgs, _, _, _ := e.Messages(t.Context(), session)
	var steps []string
	var saved []SavedChange
	details := map[string]Detail{}
	for _, m := range msgs {
		if m.Role == "activity" {
			steps = append(steps, m.Body)
			if m.Detail {
				d, err := e.ActivityDetail(t.Context(), session, m.ID)
				if err != nil {
					t.Fatal(err)
				}
				details[m.Body] = d
			}
		}
		saved = append(saved, m.Saved...)
	}
	if got := strings.Join(steps, "|"); got != "Searched for func main|Read main.go|Changed main.go|Changed main.go|Wrote cmd/start.go|Ran cat main.go; exit 2" {
		t.Fatal(got)
	}
	if !strings.Contains(details["Changed main.go"].Diff, "-\trun()\n+\tstart()") || !strings.Contains(details["Wrote cmd/start.go"].Diff, "+func start") || !strings.HasPrefix(details["Ran cat main.go; exit 2"].Output, "$ cat main.go") {
		t.Fatalf("%+v", details)
	}
	// Two edits to one file undo together.
	if len(saved) != 2 || saved[0].Title != "main.go" || saved[1].Action != "Created" {
		t.Fatalf("%+v", saved)
	}
	for _, s := range saved {
		if err := e.UndoSave(t.Context(), session, s.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := contents(t, root, "main.go"); got != "package main\n\nfunc main() {\n}\n" {
		t.Fatalf("undo left %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "cmd/start.go")); err == nil {
		t.Fatal("undo kept a new file")
	}
}

func TestProjectPermissions(t *testing.T) {
	e := newTestEngine(t)
	root, session := linkedProject(t, e, map[string]string{
		"a.txt": "one\n", ".env": "KEY=hunter2\n", ".git/config": "[core]\n", "notes.txt": "KEY is in the env file\n",
	})
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("KEY=outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.txt")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Join(filepath.Dir(outside), "new.txt"), filepath.Join(root, "dangling.txt")); err != nil {
		t.Fatal(err)
	}
	send := func(turns ...luft.ProviderResponse) string {
		t.Helper()
		e.SetCustomProvider(&scriptedProvider{turns: append(turns, say("Done."))})
		if _, err := e.SendMessage(t.Context(), session, "Go"); err != nil {
			t.Fatal(err)
		}
		return lastResults(t, e, session)
	}
	no := func(approvals.Item) approvals.Decision { return approvals.Decision{} }
	always := func(approvals.Item) approvals.Decision { return approvals.Decision{Approved: true, Always: true} }

	stop := answer(t, e, no)
	got := send(edit("a", "a.txt", "one", "two"), call("read_file", "b", map[string]string{"path": ".env"}), call("Grep", "c", map[string]string{"pattern": "KEY"}))
	if asked := stop(); len(asked) != 2 || contents(t, root, "a.txt") != "one\n" {
		t.Fatal(asked)
	}
	if strings.Contains(got, "hunter2") || strings.Contains(got, "KEY=outside") || !strings.Contains(got, "notes.txt") {
		t.Fatal(got)
	}

	// Nothing here may even ask.
	stop = answer(t, e, always)
	got = send(
		call("read_file", "a", map[string]string{"path": "link.txt"}),
		call("read_file", "b", map[string]string{"path": "../../etc/passwd"}),
		call(writeTool, "c", map[string]string{"path": "link.txt", "content": "x"}),
		call(writeTool, "d", map[string]string{"path": "dangling.txt", "content": "x"}),
		call(writeTool, "e", map[string]string{"path": ".git/hooks/pre-commit", "content": "x"}),
		call(writeTool, "f", map[string]string{"path": "/etc/breeze", "content": "x"}),
	)
	if asked := stop(); len(asked) != 0 || strings.Contains(got, "KEY=outside") || contents(t, outside) != "KEY=outside" {
		t.Fatal(asked, got)
	}

	// "Always" covers later edits in this chat, but no commands.
	stop = answer(t, e, always)
	send(edit("a", "a.txt", "one", "two"), edit("b", "a.txt", "two", "three"), call(runTool, "c", map[string]string{"command": "true"}), call(runTool, "d", map[string]string{"command": "true"}))
	if asked := stop(); len(asked) != 2 || contents(t, root, "a.txt") != "three\n" {
		t.Fatal(asked)
	}

	// Auto mode asks only to leave the sandbox.
	if err := e.SetAuto(t.Context(), session, true); err != nil {
		t.Fatal(err)
	}
	stop = answer(t, e, no)
	got = send(call(runTool, "a", map[string]string{"command": "echo changed > b.txt"}), call(runTool, "b", map[string]any{"command": "echo out", "outside": true}))
	asked := stop()
	if want := map[bool]int{true: 1, false: 2}[shell.Sandboxed()]; len(asked) != want || strings.Contains(got, "out\n[exit 0]") {
		t.Fatal(asked, got)
	}

	// Unlinking ends access, even in the middle of a chat.
	p, err := e.Projects.Get("demo")
	if err != nil {
		t.Fatal(err)
	}
	p.Root = ""
	if _, err := e.SaveFolder(p, true); err != nil {
		t.Fatal(err)
	}
	if n := len(e.fileBindings(session)); n != 0 {
		t.Fatal("tools survive unlinking", n)
	}
}

// The setting also covers the rest of a reply that is being written.
func TestApproveForMeDuringAReply(t *testing.T) {
	e := newTestEngine(t)
	root, session := linkedProject(t, e, map[string]string{"a.txt": "1\n"})
	run := func(id string, outside bool) luft.ProviderResponse {
		return call(runTool, id, map[string]any{"command": "true", "outside": outside})
	}
	send := func(turns ...luft.ProviderResponse) {
		t.Helper()
		e.SetCustomProvider(&scriptedProvider{turns: append(turns, say("Done."))})
		if _, err := e.SendMessage(t.Context(), session, "Go"); err != nil {
			t.Fatal(err)
		}
	}
	offers := map[string]bool{}
	stop := answer(t, e, func(item approvals.Item) approvals.Decision {
		offers[item.Title] = item.CanAuto
		return approvals.Decision{Approved: true, Auto: item.CanAuto}
	})
	send(run("a", true), edit("b", "a.txt", "1", "2"), edit("c", "a.txt", "2", "3"), run("d", false), run("e", true))
	asked := stop()
	want := 3
	if !shell.Sandboxed() {
		want++
	}
	if len(asked) != want || !e.Auto(t.Context(), session) || contents(t, root, "a.txt") != "3\n" {
		t.Fatal(asked)
	}
	for title, offered := range offers {
		if offered != strings.HasPrefix(title, "Change") {
			t.Fatal("wrong offer", title)
		}
	}

	// Turning it on in the menu answers a question that it covers.
	if err := e.SetAuto(t.Context(), session, false); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for len(e.Approvals.ListPending()) == 0 {
			time.Sleep(time.Millisecond)
		}
		_ = e.SetAuto(t.Context(), session, true)
	}()
	send(edit("a", "a.txt", "3", "4"))
	<-done
	if contents(t, root, "a.txt") != "4\n" {
		t.Fatal("still waiting")
	}

	// Turning it off during a reply asks from the next step.
	stop = answer(t, e, func(item approvals.Item) approvals.Decision {
		if item.Tool == runTool {
			_ = e.SetAuto(t.Context(), session, false)
		}
		return approvals.Decision{Approved: true}
	})
	send(edit("a", "a.txt", "4", "5"), run("b", true), edit("c", "a.txt", "5", "6"))
	if asked := stop(); len(asked) != 2 {
		t.Fatal(asked)
	}
}

func TestGeneralChatLooksThroughFolders(t *testing.T) {
	e := newTestEngine(t)
	root, _ := linkedProject(t, e, map[string]string{"plan.txt": "Leave on Friday\n"})
	p := &scriptedProvider{turns: []luft.ProviderResponse{
		call("list_directory", "a", map[string]string{}),
		call("read_file", "b", map[string]string{"path": "Demo/plan.txt"}),
		call("read_file", "c", map[string]string{"path": "plan.txt"}),
		say("Friday."),
	}}
	e.SetCustomProvider(p)
	if _, err := e.SendMessage(t.Context(), MainSession, "When do we leave?"); err != nil {
		t.Fatal(err)
	}
	got := lastResults(t, e, MainSession)
	if !strings.Contains(got, "Linked folders: Demo") || !strings.Contains(got, "Leave on Friday") || !strings.Contains(got, "start the path with") {
		t.Fatal(got)
	}
	if !strings.Contains(p.systems[0], "on their computer: Demo") {
		t.Fatal("the model does not know what is linked")
	}
	// It knows the other tools, but they only work once it picked up a folder.
	if err := e.SetAuto(t.Context(), MainSession, true); err != nil {
		t.Fatal(err)
	}
	plan := filepath.Join(root, "plan.txt")
	refused := 0
	for _, b := range e.fileBindings(MainSession) {
		if b.Meta.ReadOnly || b.Tool.Name == workTool {
			continue
		}
		for _, path := range []string{"Demo/plan.txt", "plan.txt", plan} {
			raw, _ := json.Marshal(map[string]any{"path": path, "content": "x", "command": "echo x > " + plan, "outside": true, "edits": []map[string]string{{"before": "Leave", "after": "x"}}})
			if out, err := b.Func(t.Context(), raw); !errors.Is(err, errNoWork) {
				t.Fatal("a general chat can change files with", b.Tool.Name, out, err)
			}
			refused++
		}
	}
	if refused != 9 || len(e.Approvals.ListPending()) != 0 || contents(t, plan) != "Leave on Friday\n" {
		t.Fatal("refused", refused)
	}
}

// A model server reads what every chat starts with only once.
func TestEveryChatStartsTheSame(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	_, project := linkedProject(t, e, map[string]string{"AGENTS.md": "Say PELICAN"})
	if _, err := e.SaveFolder(projects.Project{Name: "Trip", Title: "Trip"}, true); err != nil {
		t.Fatal(err)
	}
	trip, err := e.CreateInFolder(ctx, "Trip", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Rule", Project: "Trip", Access: "always"}, Body: "No red-eye flights"}); err != nil {
		t.Fatal(err)
	}
	task, err := e.CreateInFolder(ctx, "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.changeChat(ctx, task.ID, func(c *chats.Chat) error { c.Task = &chats.Task{Parent: project}; return nil }); err != nil {
		t.Fatal(err)
	}
	p := &replyProvider{}
	e.SetCustomProvider(p)
	start := ""
	for chat, own := range map[string]string{MainSession: "on their computer: Demo", project: "PELICAN", trip.ID: "red-eye", task.ID: "background task itself"} {
		for range 2 {
			if _, err := e.SendMessage(ctx, chat, "Hello"); err != nil {
				t.Fatal(err)
			}
		}
		first, second := p.seen[len(p.seen)-2], p.seen[len(p.seen)-1]
		tools, _ := json.Marshal(first.Tools)
		if got := first.System + string(tools); start != "" && got != start {
			t.Fatalf("this chat starts differently:\n%s\n\n%s", got, start)
		} else {
			start = got
		}
		// What belongs to this chat comes first and stays put.
		text := luft.TextContent(first.Messages[0])
		if !strings.HasPrefix(text, "<breeze>\n") || !strings.Contains(text, own) || !strings.HasSuffix(text, "Hello") {
			t.Fatal(text)
		}
		if again := luft.TextContent(second.Messages[0]); again != text || luft.TextContent(second.Messages[2]) != "Hello" {
			t.Fatal("the second message changed the first", again)
		}
		for _, m := range storedMessages(t, e, chat) {
			if strings.Contains(luft.TextContent(m.Message), "<breeze>") {
				t.Fatal("stored what only the model should see")
			}
		}
	}
	if _, err := e.startTask(ctx, task.ID, "demo", "More", "More", ModelChoice{}, false); err == nil {
		t.Fatal("a task started a task")
	}
}

func TestLineDiff(t *testing.T) {
	before := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl\nm\nn\n"
	after := strings.Replace(strings.Replace(before, "b\n", "B\n", 1), "m\n", "", 1)
	want := "@@ -1,5 +1,5 @@\n a\n-b\n+B\n c\n d\n e\n@@ -10,5 +10,4 @@\n j\n k\n l\n-m\n n\n \n"
	if got := lineDiff(before, after); got != want && !strings.HasPrefix(got, "@@ -1,5 +1,5 @@\n a\n-b\n+B\n c\n d\n e\n@@ -10,") {
		t.Fatalf("got\n%s", got)
	}
	// A real tool must be able to apply it.
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "apply", "--unidiff-zero", "--recount", "-")
	cmd.Dir = dir
	diff := strings.TrimSuffix(lineDiff(before, after), " \n")
	cmd.Stdin = strings.NewReader("--- a/f\n+++ b/f\n" + diff)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s\n%s", out, diff)
	}
	if got := contents(t, dir, "f"); got != after {
		t.Fatalf("%q", got)
	}
}

func TestLiveStepsSayWhatTheyDid(t *testing.T) {
	e := newTestEngine(t)
	_, session := linkedProject(t, e, map[string]string{"main.go": "package main\n"})
	var live []string
	p := &scriptedProvider{turns: []luft.ProviderResponse{
		call("read_file", "one", args{"path": "main.go"}), call("Grep", "two", args{"pattern": "package"}), say("Done"),
	}}
	e.SetCustomProvider(watchProvider{p, func() {
		rows, _, _, _ := e.Messages(t.Context(), session)
		live = nil
		for _, m := range rows {
			if m.Role == "activity" {
				live = append(live, m.Body)
			}
		}
	}})
	if _, err := e.SendMessage(t.Context(), session, "Look"); err != nil {
		t.Fatal(err)
	}
	if len(live) != 2 || live[0] != "Read main.go" || live[1] != "Searched for package" {
		t.Fatal(live)
	}
}

// watchProvider looks at the chat each time the model is asked.
type watchProvider struct {
	luft.Provider
	look func()
}

func (p watchProvider) Call(ctx context.Context, r luft.ProviderRequest) (luft.ProviderResponse, error) {
	p.look()
	return p.Provider.Call(ctx, r)
}

func (p watchProvider) Stream(ctx context.Context, r luft.ProviderRequest, on func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	p.look()
	return p.Provider.Stream(ctx, r, on)
}
