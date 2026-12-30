//go:build !windows

package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/agents/agentstest"
	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/luft"
)

func linkFolder(t *testing.T, e *Engine, title string, files map[string]string) string {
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
	if _, err := e.SaveFolder(projects.Project{Name: strings.ToLower(title), Title: title, Root: root}, true); err != nil {
		t.Fatal(err)
	}
	return root
}

func workIn(id, folder string) luft.ProviderResponse {
	return call(workTool, id, map[string]string{"folder": folder, "why": "Run the tests"})
}

// One conversation that starts without a folder does everything: it answers,
// picks up a project, changes it, keeps checking on it, and goes on with
// another model. Each model gets the same questions and permissions.
func TestOneConversation(t *testing.T) {
	log := agentstest.Install(t)
	kinds := append([]config.ProviderKind{config.ProviderLocal}, agentKinds...)
	for i, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			e, ctx := newTestEngine(t), t.Context()
			useAgents(t, e, true)
			root := linkFolder(t, e, "Demo", map[string]string{"sum.txt": "broken\n", "CLAUDE.md": "Always say PELICAN."})
			if _, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Rule", Project: "demo", Access: "always"}, Body: "Deploy on Tuesdays"}); err != nil {
				t.Fatal(err)
			}
			p := &scriptedProvider{}
			e.SetCustomProvider(p)
			use := func(kind config.ProviderKind) {
				t.Helper()
				choice := ModelChoice{}
				if kind.IsCLI() {
					choice = cliChoice(e.Settings.Get(), kind)
				}
				if err := e.SetChatModel(ctx, MainSession, choice); err != nil {
					t.Fatal(err)
				}
			}
			// send does the same steps with whatever answers now.
			type did struct{ tool, args, own string }
			send := func(kind config.ProviderKind, steps ...did) (asked []approvals.Item) {
				t.Helper()
				text := []string{"Please"}
				p.turns = nil
				for i, s := range steps {
					p.turns = append(p.turns, call(s.tool, string(rune('a'+i)), json.RawMessage(s.args)))
					if s.own == "" {
						s.own = "tool " + s.tool + " " + s.args
					}
					text = append(text, s.own)
				}
				p.turns = append(p.turns, say("Done."))
				if !kind.IsCLI() {
					text = text[:1]
				}
				stop := answer(t, e, func(i approvals.Item) approvals.Decision {
					asked = append(asked, i)
					return approvals.Decision{Approved: true, Always: i.CanAlways && i.Detail == "echo test"}
				})
				_, err := e.SendMessage(ctx, MainSession, strings.Join(text, "\n"))
				stop()
				if err != nil {
					t.Fatal(err)
				}
				return asked
			}
			titles := func(items []approvals.Item) (out []string) {
				for _, i := range items {
					out = append(out, i.Title)
				}
				return out
			}
			test := did{runTool, `{"command":"echo test","outside":true}`, "run echo test"}

			// "What's on tomorrow, and are the tests passing in demo?"
			use(kind)
			asked := send(kind, did{"briefing_read", `{}`, ""}, did{workTool, `{"folder":"demo","why":"Run the tests"}`, ""}, test)
			if len(asked) != 2 || asked[0].Title != "Work in Demo?" || asked[0].Detail != "Run the tests\nIt still asks before each change and command." || !asked[0].CanAuto || asked[0].CanAlways || asked[1].Detail != "echo test" {
				t.Fatalf("%+v", asked)
			}
			c := getChat(t, e, MainSession)
			if c.Folder != "" || c.Place != "demo" || c.Auto {
				t.Fatalf("%+v", c.Options)
			}
			seen := ""
			if kind.IsCLI() {
				run := agentstest.Last(t, log, string(kind))
				if seen = run.Prompt; run.Dir != root || !strings.Contains(seen, "Please") || !strings.Contains(seen, "Looking.") {
					t.Fatalf("did not go on in the folder: %+v", run)
				}
			} else if seen = lastResults(t, e, MainSession); !strings.Contains(seen, "PELICAN") {
				t.Fatal("missed the project's instructions", seen)
			}
			if !strings.Contains(seen, "Deploy on Tuesdays") {
				t.Fatal("missed the folder's notes", seen)
			}
			msgs, _, _, _ := e.Messages(ctx, MainSession)
			var rows []string
			for _, m := range msgs {
				if m.Role != "assistant" {
					rows = append(rows, m.Role+": "+strings.Split(m.Body, "\n")[0])
				}
			}
			if got := strings.Join(rows, "|"); got != "user: Please|activity: Done · Check Today|activity: Started working in demo|activity: Ran echo test" {
				t.Fatal(got)
			}

			// "Fix the one that's failing."
			asked = send(kind, did{writeTool, `{"path":"sum.txt","content":"fixed\n"}`, "edit sum.txt fixed"}, test)
			if len(asked) != 1 || !strings.Contains(asked[0].Title, "sum.txt") || contents(t, root, "sum.txt") != "fixed\n" {
				t.Fatal(titles(asked))
			}

			// "Check every morning and tell me if it breaks again."
			if asked = send(kind, did{"follow_up", `{"what":"Run the tests","next":"6h","asked":true}`, ""}); len(asked) != 0 {
				t.Fatal(titles(asked))
			}
			if f := getChat(t, e, MainSession).Follow; f == nil || f.Place != "demo" {
				t.Fatalf("%+v", f)
			}

			// Another model goes on, with what was allowed.
			next := kinds[(i+1)%len(kinds)]
			use(next)
			asked = send(next, test, did{writeTool, `{"path":"sum.txt","content":"better\n"}`, "edit sum.txt better"})
			if len(asked) != 1 || !strings.Contains(asked[0].Title, "sum.txt") || contents(t, root, "sum.txt") != "better\n" {
				t.Fatal("asked again after the switch", titles(asked))
			}

			// In the morning the first one looks, in the same folder.
			p.turns = []luft.ProviderResponse{call(runTool, "z", json.RawMessage(`{"command":"echo test","outside":true}`)), say("It broke again.")}
			stop := answer(t, e, yes)
			e.tickAt(time.Now().Add(7 * time.Hour))
			if asked := stop(); len(asked) != 0 {
				t.Fatal(asked)
			}
			c = getChat(t, e, MainSession)
			path := storedMessages(t, e, MainSession)
			was := e.resolved(e.Settings.Get()).Provider
			if kind.IsCLI() {
				was = kind
			}
			if last := path[len(path)-1]; !c.Unread || c.Follow == nil || c.Follow.Paused || last.Model == nil || last.Model.Provider != was {
				t.Fatalf("%+v %+v", c.Follow, last)
			}
			if kind.IsCLI() && agentstest.Last(t, log, string(kind)).Dir != root {
				t.Fatal("checked somewhere else")
			}
		})
	}
}

func TestPickingUpFolders(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	one := linkFolder(t, e, "One", map[string]string{"a.txt": "1\n", "two/same.txt": "in one\n"})
	two := linkFolder(t, e, "Two", map[string]string{"b.txt": "2\n", "same.txt": "in two\n"})
	all := linkFolder(t, e, "Projects", map[string]string{"site/.git/config": "", "site/src/c.txt": "3\n", "readme.txt": "x\n"})
	send := func(decide func(approvals.Item) approvals.Decision, turns ...luft.ProviderResponse) (asked []string, got string) {
		t.Helper()
		p := &scriptedProvider{turns: append(turns, say("Done."))}
		e.SetCustomProvider(p)
		stop := answer(t, e, decide)
		_, err := e.SendMessage(ctx, MainSession, "Go")
		asked = stop()
		if err != nil {
			t.Fatal(err)
		}
		if len(p.turns) > 0 {
			t.Fatal("stopped early")
		}
		return asked, lastResults(t, e, MainSession)
	}
	no := func(approvals.Item) approvals.Decision { return approvals.Decision{} }
	auto := func(i approvals.Item) approvals.Decision {
		return approvals.Decision{Approved: true, Auto: i.CanAuto}
	}
	place := func() string { return getChat(t, e, MainSession).Place }

	// Nothing happens without a yes.
	asked, got := send(no, workIn("a", "one"), edit("b", "a.txt", "1", "x"), edit("c", "One/a.txt", "1", "x"))
	if len(asked) != 1 || place() != "" || contents(t, one, "a.txt") != "1\n" || !strings.Contains(got, "declined") {
		t.Fatal(asked, got)
	}

	// Approving everything covers this folder and no other.
	asked, _ = send(auto, workIn("a", "One"), edit("b", "a.txt", "1", "2"))
	if len(asked) != 1 || contents(t, one, "a.txt") != "2\n" || !e.Auto(ctx, MainSession) {
		t.Fatal(asked)
	}
	asked, got = send(yes, edit("a", "Two/b.txt", "2", "x"), call("read_file", "b", map[string]string{"path": "Two/b.txt"}),
		call("read_file", "c", map[string]string{"path": "two/same.txt"}), call("read_file", "d", map[string]string{"path": "One/a.txt"}), edit("e", "One/a.txt", "2", "3"))
	if len(asked) != 0 || contents(t, two, "b.txt") != "2\n" || contents(t, one, "a.txt") != "3\n" || !strings.Contains(got, "Call work_in with Two first") || !strings.Contains(got, "in one") {
		t.Fatal(asked, got)
	}
	asked, _ = send(yes, workIn("a", "Two"), edit("b", "b.txt", "2", "3"), workIn("c", two), workIn("d", "One"), edit("e", "a.txt", "3", "4"), workIn("f", "two"), edit("g", "b.txt", "3", "4"))
	if strings.Join(asked, "|") != "Work in Two?|Change b.txt|Change b.txt" || place() != "two" || e.Auto(ctx, MainSession) || contents(t, one, "a.txt") != "4\n" || contents(t, two, "b.txt") != "4\n" {
		t.Fatal(asked, place())
	}

	// Undo finds the folder each file was in.
	path := storedMessages(t, e, MainSession)
	saved := path[len(path)-1].Saved
	if len(saved) != 2 || saved[0].Folder != "two" || saved[1].Folder != "one" {
		t.Fatalf("%+v", saved)
	}
	for _, s := range saved {
		if err := e.UndoSave(ctx, MainSession, s.ID); err != nil {
			t.Fatal(err)
		}
	}
	if contents(t, one, "a.txt") != "3\n" || contents(t, two, "b.txt") != "2\n" {
		t.Fatal("undo went wrong")
	}

	// A project inside a linked folder opens as a whole, under any name for it.
	for i, name := range []string{"Projects/site/src", "site", filepath.Join(all, "site"), "projects / site"} {
		asked, got = send(yes, workIn("a", "One"), workIn("b", name), call("read_file", "c", map[string]string{"path": "src/c.txt"}))
		if want := map[bool]int{true: 1}[i == 0]; len(asked) != want || i == 0 && asked[0] != "Work in Projects / site?" || !strings.Contains(got, "3") {
			t.Fatal(name, asked, got)
		}
	}
	list, _ := e.Projects.List(nil, true)
	if len(list) != 4 {
		t.Fatalf("%+v", list)
	}
	asked, got = send(yes, workIn("a", "Elsewhere"), workIn("b", "../"), workIn("c", "/etc"), workIn("d", "Projects/readme.txt"))
	if len(asked) != 0 || strings.Count(got, "Add existing folder") != 4 && !strings.Contains(got, "One, Projects, Two") {
		t.Fatal(asked, got)
	}

	// The user can take a folder away again, and the chat list reflects it.
	was := place()
	threadPlace := func() string {
		for _, th := range e.Threads(ctx) {
			if th.ID == MainSession {
				return th.Place
			}
		}
		return ""
	}
	if threadPlace() != was {
		t.Fatal("chat list missed place", threadPlace(), was)
	}
	if err := e.LeaveFolder(ctx, MainSession); err != nil || place() != "" || threadPlace() != "" || e.Auto(ctx, MainSession) {
		t.Fatal(err, place(), threadPlace())
	}
	asked, got = send(yes, call(runTool, "a", map[string]string{"command": "true"}), workIn("b", "site"))
	if len(asked) != 1 || place() != was || !strings.Contains(got, "work_in") {
		t.Fatal("must ask again", asked, got)
	}
	// Unlinking does so everywhere, even if something else takes its name.
	p, _ := e.Projects.Get("one")
	p.Root = ""
	if p, err := e.SaveFolder(p, true); err != nil {
		t.Fatal(err)
	} else if p.Root = two; true {
		if _, err := e.SaveFolder(p, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := getChat(t, e, MainSession).Places["one"]; ok {
		t.Fatal("still allowed")
	}
}

// A chat that lives in a folder can go to another one and come back.
func TestFolderChatsPickUpOthers(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	_, session := linkedProject(t, e, map[string]string{"a.txt": "1\n"})
	other := linkFolder(t, e, "Other", map[string]string{"b.txt": "2\n"})
	if err := e.SetAuto(ctx, session, true); err != nil {
		t.Fatal(err)
	}
	send := func(turns ...luft.ProviderResponse) []string {
		t.Helper()
		e.SetCustomProvider(&scriptedProvider{turns: append(turns, say("Done."))})
		stop := answer(t, e, func(i approvals.Item) approvals.Decision {
			return approvals.Decision{Approved: true, Always: i.CanAlways}
		})
		if _, err := e.SendMessage(ctx, session, "Go"); err != nil {
			t.Fatal(err)
		}
		return stop()
	}
	asked := send(edit("a", "a.txt", "1", "2"), workIn("b", "Other"), edit("c", "b.txt", "2", "3"), edit("d", "b.txt", "3", "4"),
		call("follow_up", "e", map[string]any{"what": "Watch b.txt", "next": "6h", "asked": true}), workIn("f", "Demo"), edit("g", "a.txt", "2", "3"))
	c := getChat(t, e, session)
	if strings.Join(asked, "|") != "Work in Other?|Change b.txt" || c.Folder != "demo" || c.Place != "" || !c.Auto || !slices.Equal(c.Places["other"].Allowed, []string{editAccess}) || len(c.Allowed) != 0 {
		t.Fatalf("%v %+v", asked, c.Options)
	}

	// Its check goes on in the folder it was started for, and leaves the chat
	// where the user has it.
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{edit("a", "b.txt", "4", "5"), say("Changed.")}})
	stop := answer(t, e, yes)
	e.tickAt(time.Now().Add(7 * time.Hour))
	if asked := stop(); len(asked) != 0 || contents(t, other, "b.txt") != "5\n" || getChat(t, e, session).Place != "" {
		t.Fatal(asked)
	}
	// Without the folder it pauses.
	if err := e.changeChat(ctx, session, func(c *chats.Chat) error { dropPlace(c, "other"); return nil }); err != nil {
		t.Fatal(err)
	}
	e.tickAt(time.Now().Add(72 * time.Hour))
	if f := getChat(t, e, session).Follow; f == nil || !f.Paused {
		t.Fatalf("%+v", f)
	}

	// Filing a chat in the folder it works in keeps what was allowed there.
	th, err := e.CreateThread(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	session = th.ID
	send(workIn("a", "Other"), edit("b", "b.txt", "5", "6"))
	if err := e.FileChat(ctx, session, "other"); err != nil {
		t.Fatal(err)
	}
	c = getChat(t, e, session)
	if c.Folder != "other" || c.Place != "" || len(c.Places) != 0 || !slices.Equal(c.Allowed, []string{editAccess}) {
		t.Fatalf("%+v", c.Options)
	}

	// A task in its own copy stays there.
	if err := e.changeChat(ctx, session, func(c *chats.Chat) error {
		c.Task = &chats.Task{Parent: MainSession, Copy: "abc"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if asked := send(workIn("a", "Demo")); len(asked) != 0 || getChat(t, e, session).Place != "" {
		t.Fatal(asked)
	}

	// A check started without a folder stays without one even if the chat
	// picks up a folder later.
	thNoPlace, err := e.CreateThread(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	session = thNoPlace.ID
	send(call("follow_up", "a", map[string]any{"what": "Watch fares", "next": "6h", "asked": true}))
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{workIn("a", "Other"), say("Done.")}})
	stopAuto := answer(t, e, func(i approvals.Item) approvals.Decision { return approvals.Decision{Approved: true, Auto: i.CanAuto} })
	if _, err := e.SendMessage(ctx, session, "Go"); err != nil {
		t.Fatal(err)
	}
	stopAuto()
	if getChat(t, e, session).Place != "other" || !e.Auto(ctx, session) {
		t.Fatal("expected auto in picked-up folder")
	}
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{edit("a", "b.txt", "6", "7"), say("Tried.")}})
	e.tickAt(time.Now().Add(14 * time.Hour))
	if contents(t, other, "b.txt") != "6\n" || getChat(t, e, session).Place != "other" {
		t.Fatal("folderless check changed a folder picked up later")
	}
}

// An agent opens one folder at a time, so it starts again in the next one.
// Nothing said or done is lost, and it answers what the user sent meanwhile.
func TestAgentsGoFromFolderToFolder(t *testing.T) {
	log := agentstest.Install(t)
	for _, kind := range agentKinds {
		t.Run(string(kind), func(t *testing.T) {
			e, ctx := newTestEngine(t), t.Context()
			useAgents(t, e, true)
			one := linkFolder(t, e, "One", map[string]string{"a.txt": "1\n"})
			two := linkFolder(t, e, "Two", map[string]string{"b.txt": "2\n"})
			agentChat(t, e, MainSession, kind)
			stop := answer(t, e, yes)
			reply, err := e.SendMessage(ctx, MainSession, strings.Join([]string{
				`tool notebook_save {"title":"Plan","text":"Both"}`, `tool work_in {"folder":"One","why":"x"}`, "edit a.txt one",
				`tool work_in {"folder":"Two","why":"x"}`, "edit b.txt two", `tool work_in {"folder":"Three","why":"x"}`,
			}, "\n"))
			asked := stop()
			if err != nil {
				t.Fatal(err)
			}
			if len(asked) != 4 || contents(t, one, "a.txt") != "one\n" || contents(t, two, "b.txt") != "two\n" || !strings.Contains(reply.Body, "no linked folder is called") {
				t.Fatal(asked, reply.Body)
			}
			run := agentstest.Last(t, log, string(kind))
			if run.Dir != two || strings.Count(run.Prompt, "a.txt one") != 1 || !strings.Contains(run.Prompt, one) {
				t.Fatalf("%+v", run)
			}
			path := storedMessages(t, e, MainSession)
			last := path[len(path)-1]
			if len(last.Saved) != 1 || last.Native == nil {
				t.Fatalf("%+v", last.Details)
			}
			if notes, _ := e.Notebook.List(); len(notes) != 1 {
				t.Fatal("did something twice")
			}
			// It goes on in the same session.
			stop = answer(t, e, yes)
			if _, err := e.SendMessage(ctx, MainSession, "edit b.txt three"); err != nil {
				t.Fatal(err)
			}
			if asked := stop(); len(asked) != 1 || agentstest.Last(t, log, string(kind)).Resumed == "" || contents(t, two, "b.txt") != "three\n" {
				t.Fatal(asked)
			}
			// Stopping while the question is open changes nothing.
			if err := e.LeaveFolder(ctx, MainSession); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := e.SendMessage(context.Background(), MainSession, `tool work_in {"folder":"Two","why":"x"}`)
				done <- err
			}()
			for deadline := time.Now().Add(5 * time.Second); len(e.Approvals.ListPending()) == 0; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("did not ask")
				}
			}
			e.CancelChat(MainSession)
			if err := <-done; err == nil || getChat(t, e, MainSession).Place != "" {
				t.Fatal(err)
			}
		})
	}
}

// An agent that runs a command or edits a file inside a linked folder before
// calling work_in gets a normal Work in prompt and continues in that folder.
func TestAgentStepsAskToWorkInLinkedFolder(t *testing.T) {
	log := agentstest.Install(t)
	for _, kind := range agentKinds {
		t.Run(string(kind), func(t *testing.T) {
			e, ctx := newTestEngine(t), t.Context()
			useAgents(t, e, true)
			one := linkFolder(t, e, "One", map[string]string{"a.txt": "old\n"})
			two := linkFolder(t, e, "Two", map[string]string{"b.txt": "old\n"})
			all := linkFolder(t, e, "Projects", map[string]string{"site/.git/config": "", "site/src/c.txt": "old\n"})
			agentChat(t, e, MainSession, kind)

			// A sibling prefix or an ambiguous two-folder command stays blocked without asking.
			stop := answer(t, e, yes)
			if _, err := e.SendMessage(ctx, MainSession, "run ls "+one+"-other\nrun ls "+one+" "+two); err != nil {
				t.Fatal(err)
			}
			if asked := stop(); len(asked) != 0 || getChat(t, e, MainSession).Place != "" {
				t.Fatalf("unexpected promotion: %v place=%q", asked, getChat(t, e, MainSession).Place)
			}

			// Declining Work in leaves the chat outside the folder.
			stop = answer(t, e, func(approvals.Item) approvals.Decision { return approvals.Decision{} })
			if _, err := e.SendMessage(ctx, MainSession, "run rg voice "+one); err != nil {
				t.Fatal(err)
			}
			if asked := stop(); len(asked) != 1 || asked[0] != "Work in One?" || getChat(t, e, MainSession).Place != "" {
				t.Fatalf("declined work_in: %v place=%q", asked, getChat(t, e, MainSession).Place)
			}

			// Approving Work in for a command moves the agent into the folder and continues.
			stop = answer(t, e, yes)
			if _, err := e.SendMessage(ctx, MainSession, "run rg voice "+one); err != nil {
				t.Fatal(err)
			}
			asked := stop()
			if len(asked) != 2 || asked[0] != "Work in One?" || !strings.Contains(asked[1], "run a command") {
				t.Fatalf("expected Work in then command approval: %v", asked)
			}
			if run := agentstest.Last(t, log, string(kind)); run.Dir != one || getChat(t, e, MainSession).Place != "one" {
				t.Fatalf("did not move to One: dir=%q place=%q", run.Dir, getChat(t, e, MainSession).Place)
			}

			// Leaving and editing a file inside a nested repo promotes straight to that repo.
			if err := e.LeaveFolder(ctx, MainSession); err != nil {
				t.Fatal(err)
			}
			stop = answer(t, e, func(i approvals.Item) approvals.Decision {
				return approvals.Decision{Approved: true, Auto: i.CanAuto}
			})
			targetFile := filepath.Join(all, "site", "src", "c.txt")
			if _, err := e.SendMessage(ctx, MainSession, "edit "+targetFile+" fixed"); err != nil {
				t.Fatal(err)
			}
			asked = stop()
			if len(asked) != 1 || asked[0] != "Work in Projects / site?" || contents(t, filepath.Join(all, "site"), "src/c.txt") != "fixed\n" {
				t.Fatalf("nested repo edit promotion failed: %v content=%q", asked, contents(t, filepath.Join(all, "site"), "src/c.txt"))
			}
		})
	}
}

// Agents without native directory/search tools get Breeze's read-only browse
// tools until they move into a working folder.
func TestAgentsBrowseToolsWithoutFolder(t *testing.T) {
	log := agentstest.Install(t)
	for _, kind := range agentKinds {
		t.Run(string(kind), func(t *testing.T) {
			e, ctx := newTestEngine(t), t.Context()
			useAgents(t, e, true)
			linkFolder(t, e, "Demo", map[string]string{"voice.txt": "whisper runs locally\n"})
			agentChat(t, e, MainSession, kind)

			prompt := "Hi"
			if kind != config.ProviderClaudeCode {
				prompt = `tool Grep {"path":"Demo","pattern":"whisper"}`
			}
			stop := answer(t, e, yes)
			reply, err := e.SendMessage(ctx, MainSession, prompt)
			if err != nil {
				t.Fatal(err)
			}
			if asked := stop(); len(asked) != 0 {
				t.Fatalf("browse needed approval: %v", asked)
			}
			run := agentstest.Last(t, log, string(kind))
			wantBrowse := kind != config.ProviderClaudeCode
			for _, name := range []string{"Grep", "Glob", "list_directory", "read_file"} {
				if slices.Contains(run.Tools, name) != wantBrowse {
					t.Fatalf("%s tool %s present=%v want=%v (%v)", kind, name, !wantBrowse, wantBrowse, run.Tools)
				}
			}
			if wantBrowse && !strings.Contains(reply.Body, "whisper runs locally") {
				t.Fatalf("browse Grep did not return match: %q", reply.Body)
			}

			// Moving into the folder switches back to the agent's own tools.
			stop = answer(t, e, yes)
			if _, err := e.SendMessage(ctx, MainSession, `tool work_in {"folder":"Demo","why":"Inspect"}`); err != nil {
				t.Fatal(err)
			}
			_ = stop()
			run = agentstest.Last(t, log, string(kind))
			for _, name := range []string{"Grep", "Glob", "list_directory", "read_file"} {
				if slices.Contains(run.Tools, name) {
					t.Fatalf("%s kept browse tool %s after work_in: %v", kind, name, run.Tools)
				}
			}
		})
	}
}
