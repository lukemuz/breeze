//go:build !windows

package engine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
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
	"github.com/lukemuz/luft"
)

var agentKinds = []config.ProviderKind{config.ProviderClaudeCode, config.ProviderCodex, config.ProviderAntigravity}

func useAgents(t *testing.T, e *Engine, on bool) {
	t.Helper()
	if _, err := e.Settings.Update(func(cfg *config.Settings) {
		for _, kind := range agentKinds {
			cfg.Agents[string(kind)] = config.AgentConfig{On: on}
		}
	}); err != nil {
		t.Fatal(err)
	}
}

func agentChat(t *testing.T, e *Engine, session string, kind config.ProviderKind) {
	t.Helper()
	if err := e.SetChatModel(t.Context(), session, cliChoice(e.Settings.Get(), kind)); err != nil {
		t.Fatal(err)
	}
}

func yes(approvals.Item) approvals.Decision { return approvals.Decision{Approved: true} }

func TestAgentsInChat(t *testing.T) {
	for _, kind := range agentKinds {
		t.Run(string(kind), func(t *testing.T) {
			log := agentstest.Install(t)
			e := newTestEngine(t)
			ctx, id := t.Context(), string(kind)
			choice := cliChoice(e.Settings.Get(), kind)
			if e.SetChatModel(ctx, MainSession, choice) == nil {
				t.Fatal("an agent must be turned on first")
			}
			useAgents(t, e, true)
			agentChat(t, e, MainSession, kind)
			send := func(session, text string) agentstest.Run {
				t.Helper()
				if _, err := e.SendMessage(ctx, session, text); err != nil {
					t.Fatal(err)
				}
				return agentstest.Last(t, log, id)
			}
			// It gets Breeze's tools, and not those it has itself.
			run := send(MainSession, `tool notebook_save {"title":"Trip","text":"Pack a tent"}`)
			for _, name := range []string{saveTool, "notebook_search", "conversation_search", "artifact_write", "follow_up", taskTool, "remember"} {
				if !slices.Contains(run.Tools, name) {
					t.Fatal("missing", name, run.Tools)
				}
			}
			for _, name := range []string{"read_file", editTool, runTool, "web_fetch", "web_search", "Grep"} {
				if slices.Contains(run.Tools, name) {
					t.Fatal("unneeded", name)
				}
			}
			if run.Dir == e.DataDir || len(run.Leaked) > 0 {
				t.Fatalf("%+v", run)
			}
			path := storedMessages(t, e, MainSession)
			last := path[len(path)-1]
			if len(last.Saved) != 1 || last.Saved[0].Title != "Trip" || last.Native == nil || *last.Model != choice {
				t.Fatalf("%+v", last.Details)
			}
			if err := e.UndoSave(ctx, MainSession, last.Saved[0].ID); err != nil {
				t.Fatal(err)
			}

			// It continues its session, until what it was told changes.
			run = send(MainSession, "second")
			if run.Resumed != "session-"+id || strings.Contains(run.Prompt, "Pack a tent") || !strings.Contains(run.Prompt, "undid") {
				t.Fatal("did not resume", run.Resumed, run.Prompt)
			}
			n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Shared", Access: "general"}, Body: "new live content"})
			if err != nil {
				t.Fatal(err)
			}
			if err := e.SetChatNotes(ctx, MainSession, []string{n.ID}); err != nil {
				t.Fatal(err)
			}
			if run = send(MainSession, "pelican"); run.Resumed != "" || !strings.Contains(run.Prompt, "new live content") || !strings.Contains(run.Prompt, "second") {
				t.Fatal("missed new context", run.Prompt)
			}
			other, err := e.CreateThread(ctx, "Other")
			if err != nil {
				t.Fatal(err)
			}
			agentChat(t, e, other.ID, kind)
			if next := send(other.ID, "elsewhere"); next.Resumed != "" || next.Dir == run.Dir || strings.Contains(next.Prompt, "pelican") {
				t.Fatal("chats are mixed up")
			}

			useAgents(t, e, false)
			before := len(storedMessages(t, e, MainSession))
			if _, err := e.SendMessage(ctx, MainSession, "blocked"); err == nil || len(storedMessages(t, e, MainSession)) != before {
				t.Fatal("still answers after being turned off", err)
			}
		})
	}
}

func TestAgentsWorkInProjects(t *testing.T) {
	log := agentstest.Install(t)
	for _, kind := range agentKinds {
		t.Run(string(kind), func(t *testing.T) {
			e := newTestEngine(t)
			useAgents(t, e, true)
			root, session := linkedProject(t, e, map[string]string{"a.txt": "old\n"})
			agentChat(t, e, session, kind)

			stop := answer(t, e, func(i approvals.Item) approvals.Decision {
				if i.SessionID != session || !i.CanAlways {
					t.Errorf("%+v", i)
				}
				return approvals.Decision{Approved: true, Always: strings.Contains(i.Title, "change")}
			})
			if _, err := e.SendMessage(t.Context(), session, "edit a.txt one\nedit a.txt two\nrun make test"); err != nil {
				t.Fatal(err)
			}
			asked := stop()
			if len(asked) != 2 || !strings.Contains(asked[0], "a.txt") || !strings.Contains(asked[1], "run a command") {
				t.Fatal(asked)
			}
			if contents(t, root, "a.txt") != "two\n" || agentstest.Last(t, log, string(kind)).Dir != root {
				t.Fatal("did not work in the folder")
			}

			// Its steps are in the chat, with their diffs.
			msgs, _, _, _ := e.Messages(t.Context(), session)
			var rows []string
			for _, m := range msgs {
				rows = append(rows, m.Role+": "+m.Body)
				if strings.HasPrefix(m.Body, "Changed ") {
					if d, err := e.ActivityDetail(t.Context(), session, m.ID); err != nil || !strings.Contains(d.Diff, "+one") && !strings.Contains(d.Diff, "+two") {
						t.Fatal(d, err)
					}
				}
			}
			if len(rows) != 6 || rows[1] != "assistant: Looking." || !strings.HasPrefix(rows[2], "activity: Changed ") || rows[4] != "activity: Ran make test" || rows[5] != "assistant: "+string(kind)+" answer" {
				t.Fatal(strings.Join(rows, "\n"))
			}

			// Another model continues from them, without tools it lacks.
			p := &scriptedProvider{turns: []luft.ProviderResponse{say("I see.")}}
			e.SetCustomProvider(p)
			if err := e.SetChatModel(t.Context(), session, ModelChoice{}); err != nil {
				t.Fatal(err)
			}
			if _, err := e.SendMessage(t.Context(), session, "What happened?"); err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(p.requests[0])
			if !strings.Contains(string(raw), "[Ran make test]") || strings.Contains(string(raw), `"tool_use"`) {
				t.Fatal(string(raw))
			}

			// Unlinking the folder stops an agent that is working there.
			agentChat(t, e, session, kind)
			done := make(chan error, 1)
			go func() { _, err := e.SendMessage(context.Background(), session, "hang"); done <- err }()
			for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				if run := agentstest.Last(t, log, string(kind)); strings.HasSuffix(strings.TrimSpace(run.Prompt), "hang") {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("did not start")
				}
			}
			project, err := e.Projects.Get("demo")
			if err != nil {
				t.Fatal(err)
			}
			project.Root = ""
			if _, err := e.SaveFolder(project, true); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("finished")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("still working in an unlinked folder")
			}
		})
	}
}

func TestAgentCommands(t *testing.T) {
	log := agentstest.Install(t)
	for _, kind := range agentKinds {
		t.Run(string(kind), func(t *testing.T) {
			e := newTestEngine(t)
			ctx := t.Context()
			useAgents(t, e, true)
			_, session := linkedProject(t, e, map[string]string{"a.txt": "old\n"})
			agentChat(t, e, session, kind)
			latest := func() agentstest.Run { return agentstest.Last(t, log, string(kind)) }
			send := func(session, text string) agentstest.Run {
				t.Helper()
				if _, err := e.SendMessage(ctx, session, text); err != nil {
					t.Fatal(err)
				}
				return latest()
			}
			last := func() string {
				rows := said(t, e, session)
				return rows[len(rows)-1]
			}

			if list, err := e.AgentCommands(ctx, session); err != nil || len(list) < 2 {
				t.Fatal(list, err)
			}
			// A command goes without anything in front, next to what Breeze adds.
			if run := send(session, "/check a.txt"); run.Command != "/check a.txt" || !strings.Contains(run.Prompt, "inside Breeze") || !strings.HasPrefix(last(), "assistant: Ran /check a.txt") {
				t.Fatalf("%+v %s", run, last())
			}
			if run := send(session, "/compact"); run.Command != "/compact" || run.Resumed != "session-"+string(kind) || last() != "assistant: Compacted" {
				t.Fatalf("%+v %s", run, last())
			}
			if run := send(session, "next"); run.Command != "" || run.Resumed != "session-"+string(kind) {
				t.Fatalf("%+v", run)
			}
			// Anything else is a message, also while it works.
			if run := send(session, "/clear"); run.Command != "" || !strings.Contains(run.Prompt, "Current user message:\n/clear") {
				t.Fatalf("%+v", run)
			}
			idle := func() bool { return !e.SessionBusy(session) && len(e.Waiting(ctx, session)) == 0 }
			if kind == config.ProviderClaudeCode {
				while(t, e, session, "hear", "/reset", func([]ChatMessage) bool {
					_, _, draft, _ := e.Messages(ctx, session)
					return strings.Contains(draft, "Looking.")
				})
				eventually(t, "the reply", idle)
				if !strings.Contains(last(), "Heard The user says:\n/reset") {
					t.Fatal(last())
				}
			} else {
				// These run a command once they are done.
				while(t, e, session, "run something", "/check b.txt", func([]ChatMessage) bool { return len(e.Approvals.ListPending()) > 0 })
				for _, a := range e.Approvals.ListPending() {
					_, _ = e.Approvals.Resolve(a.ID, true)
				}
				eventually(t, "the reply", idle)
				if latest().Command != "/check b.txt" || last() != "assistant: Ran /check b.txt" {
					t.Fatal(latest(), last())
				}
			}

			// Without a folder an agent only looks, so it has none.
			agentChat(t, e, MainSession, kind)
			if list, err := e.AgentCommands(ctx, MainSession); err != nil || list == nil || len(list) != 0 {
				t.Fatal(list, err)
			}
			if run := send(MainSession, "/compact"); run.Command != "" {
				t.Fatalf("%+v", run)
			}
		})
	}
}

func TestChatEffort(t *testing.T) {
	log := agentstest.Install(t)
	for _, kind := range agentKinds {
		t.Run(string(kind), func(t *testing.T) {
			e := newTestEngine(t)
			ctx := t.Context()
			useAgents(t, e, true)
			agentChat(t, e, MainSession, kind)
			send := func(text string) agentstest.Run {
				t.Helper()
				if _, err := e.SendMessage(ctx, MainSession, text); err != nil {
					t.Fatal(err)
				}
				return agentstest.Last(t, log, string(kind))
			}
			if run := send("one"); run.Effort != "" {
				t.Fatalf("%+v", run)
			}
			if err := e.SetChatEffort(ctx, MainSession, "huge"); err == nil || !strings.Contains(err.Error(), "auto, low, high") {
				t.Fatal(err)
			}
			// It holds for every reply, in the same session.
			if err := e.SetChatEffort(ctx, MainSession, "high"); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if run := send("two"); run.Effort != "high" || run.Resumed == "" {
					t.Fatalf("%+v", run)
				}
			}
			if m := e.ChatModel(ctx, MainSession); m.Effort != "high" {
				t.Fatalf("%+v", m)
			}
			// An agent's session remembers it, so going back needs another one.
			if err := e.SetChatEffort(ctx, MainSession, "auto"); err != nil {
				t.Fatal(err)
			}
			if run := send("three"); run.Effort != "" || run.Resumed != "" || !strings.Contains(run.Prompt, "two") {
				t.Fatalf("%+v", run)
			}
			if run := send("four"); run.Resumed == "" {
				t.Fatalf("%+v", run)
			}
			if kind == config.ProviderAntigravity {
				// Most of its models have one level, so another is another model.
				if err := e.SetChatEffort(ctx, MainSession, "low"); err != nil {
					t.Fatal(err)
				}
				if err := e.SetChatModel(ctx, MainSession, ModelChoice{Provider: kind, Model: "example-high"}); err != nil {
					t.Fatal(err)
				}
				if m := e.ChatModel(ctx, MainSession); m.Effort != "high" {
					t.Fatalf("%+v", m)
				}
				if err := e.SetChatEffort(ctx, MainSession, "auto"); err == nil {
					t.Fatal("its level is fixed")
				}
				if err := e.SetChatEffort(ctx, MainSession, "low"); err != nil {
					t.Fatal(err)
				}
				if m := e.ChatModel(ctx, MainSession); m.Model != "example-low" || m.Effort != "low" {
					t.Fatalf("%+v", m)
				}
				if run := send("five"); run.Effort != "" || !slices.Contains(run.Args, "example-low") {
					t.Fatalf("%+v", run)
				}
			}
			if kind != config.ProviderClaudeCode {
				return
			}
			// It goes along to another model that has the level, and no other.
			effort := func(m ModelChoice) string {
				t.Helper()
				if err := e.SetChatModel(ctx, MainSession, m); err != nil {
					t.Fatal(err)
				}
				return e.ChatModel(ctx, MainSession).Effort
			}
			if err := e.SetChatEffort(ctx, MainSession, "high"); err != nil {
				t.Fatal(err)
			}
			if got := effort(ModelChoice{Provider: kind, Model: "sonnet"}); got != "high" {
				t.Fatal(got)
			}
			if got := effort(ModelChoice{Provider: kind, Model: "opus"}); got != "" {
				t.Fatal(got)
			}
			if got := effort(ModelChoice{Provider: config.ProviderCodex, Model: "gpt-large"}); got != "" {
				t.Fatal(got)
			}
		})
	}
}

func TestApproveForMeWithAgents(t *testing.T) {
	log := agentstest.Install(t)
	e := newTestEngine(t)
	useAgents(t, e, true)
	root, _ := linkedProject(t, e, map[string]string{"a.txt": "old\n"})
	for _, kind := range agentKinds {
		c, err := e.CreateInFolder(t.Context(), "demo", "")
		if err != nil {
			t.Fatal(err)
		}
		agentChat(t, e, c.ID, kind)
		stop := answer(t, e, func(item approvals.Item) approvals.Decision {
			return approvals.Decision{Approved: true, Auto: item.CanAuto}
		})
		send := func(text string) agentstest.Run {
			t.Helper()
			if _, err := e.SendMessage(t.Context(), c.ID, text); err != nil {
				t.Fatal(kind, err)
			}
			return agentstest.Last(t, log, string(kind))
		}
		run := send("try one\ntry two\nedit a.txt " + string(kind))
		if asked := stop(); len(asked) != 1 || strings.Join(run.Ran, " ") != "one two" || contents(t, root, "a.txt") != string(kind)+"\n" || !e.Auto(t.Context(), c.ID) {
			t.Fatal(kind, asked, run)
		}
		// The agent keeps its session.
		if run := send("try three"); run.Resumed == "" || strings.Join(run.Ran, " ") != "three" {
			t.Fatal(kind, run)
		}
	}
}

func TestAgentsOnlyLookInGeneralChats(t *testing.T) {
	log := agentstest.Install(t)
	e := newTestEngine(t)
	useAgents(t, e, true)
	root, _ := linkedProject(t, e, map[string]string{"a.txt": "old\n"})
	for _, kind := range agentKinds {
		agentChat(t, e, MainSession, kind)
		if err := e.SetAuto(t.Context(), MainSession, true); err != nil {
			t.Fatal(err)
		}
		stop := answer(t, e, yes)
		if _, err := e.SendMessage(t.Context(), MainSession, "edit a.txt new\nrun rm -rf /"); err != nil {
			t.Fatal(err)
		}
		run := agentstest.Last(t, log, string(kind))
		if asked := stop(); len(asked) != 0 || slices.Contains(run.Decisions, true) || run.Dir == root || !strings.Contains(run.Prompt, root) {
			t.Fatalf("%s %v %+v", kind, asked, run)
		}
	}
}

func TestAgentImagesFollowUpsAndProblems(t *testing.T) {
	log := agentstest.Install(t)
	e := newTestEngine(t)
	useAgents(t, e, true)
	for _, kind := range agentKinds {
		c, err := e.CreateThread(t.Context(), "Check")
		if err != nil {
			t.Fatal(err)
		}
		agentChat(t, e, c.ID, kind)
		if _, err := e.SendChatRequest(t.Context(), ChatRequest{SessionID: c.ID, Text: `tool follow_up {"what":"Watch it","next":"6h","asked":true}`, Attachments: []Attachment{{Name: "a.png", MediaType: "image/png", Data: "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)}}}); err != nil {
			t.Fatal(err)
		}
		if run := agentstest.Last(t, log, string(kind)); run.Images != 1 {
			t.Fatal("lost the image")
		}
		if err := e.changeFollow(c.ID, func(f *chats.Follow) {
			f.What = `x` + "\n" + `tool stay_quiet {"note":"Nothing new","next":"1d"}`
		}); err != nil {
			t.Fatal(err)
		}
		before := len(storedMessages(t, e, c.ID))
		if err := e.CheckNow(t.Context(), c.ID); err != nil {
			t.Fatal(err)
		}
		e.Wait()
		stored, err := e.Chats.Get(t.Context(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if f := stored.Follow; f == nil || len(f.Log) != 1 || f.Log[0].Note != "Nothing new" || len(storedMessages(t, e, c.ID)) != before {
			t.Fatalf("%s %+v", kind, stored.Follow)
		}
		if _, err := e.SendMessage(t.Context(), c.ID, "fail"); err == nil {
			t.Fatal("a failure looks like an answer")
		}
		short, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		if _, err := e.SendMessage(short, c.ID, "hang"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		cancel()
	}
	if e.IsBusy() {
		t.Fatal("a stopped agent is still running")
	}
}

func TestBackgroundTasks(t *testing.T) {
	log := agentstest.Install(t)
	e := newTestEngine(t)
	useAgents(t, e, true)
	root, _ := linkedProject(t, e, map[string]string{"a.txt": "old\n"})
	p := &scriptedProvider{turns: []luft.ProviderResponse{
		call(taskTool, "a", map[string]string{"title": "Fix it", "brief": "edit a.txt fixed", "folder": "Demo", "model": "codex"}),
		say("Started."),
	}}
	e.SetCustomProvider(p)
	stop := answer(t, e, yes)
	if _, err := e.SendMessage(t.Context(), MainSession, "Fix it in the background"); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if asked := stop(); len(asked) != 1 || contents(t, root, "a.txt") != "fixed\n" {
		t.Fatal("a task asks like any chat", asked)
	}
	var task Thread
	for _, th := range e.Threads(t.Context()) {
		if th.Parent == MainSession {
			task = th
		}
	}
	if task.Title != "Fix it" || task.Folder != "demo" || task.Running {
		t.Fatalf("%+v", task)
	}
	// Tasks do not start more tasks.
	if run := agentstest.Last(t, log, "codex"); slices.Contains(run.Tools, taskTool) || !slices.Contains(run.Tools, saveTool) {
		t.Fatal(run.Tools)
	}
	msgs, _, _, _ := e.Messages(t.Context(), MainSession)
	started, report := msgs[1], msgs[len(msgs)-1]
	if started.Target != task.ID || started.Body != "Started · Fix it" || !strings.HasPrefix(report.Body, jobReportMark+"Fix it finished, "+task.ID+"]") || !strings.Contains(report.Body, "codex answer") {
		t.Fatalf("%+v\n%+v", started, report)
	}
	inside, _, _, _ := e.Messages(t.Context(), task.ID)
	if !inside[0].Brief || inside[0].Body != "edit a.txt fixed" {
		t.Fatalf("%+v", inside[0])
	}

	// A report wakes a chat that is following up.
	p = &scriptedProvider{turns: []luft.ProviderResponse{
		call("follow_up", "a", map[string]any{"what": "Combine the results", "next": "2d", "asked": true}), say("I will."),
	}}
	e.SetCustomProvider(p)
	if _, err := e.SendMessage(t.Context(), MainSession, "Tell me when it is all done"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.startTask(t.Context(), MainSession, "", "More", "Look around", cliChoice(e.Settings.Get(), "claude"), false); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	c, err := e.Chats.Get(t.Context(), MainSession)
	if err != nil || c.Follow == nil || c.Follow.Next.After(time.Now()) {
		t.Fatal("not woken", c.Follow, err)
	}

	// Tasks that Breeze lost by closing say so.
	lost, err := e.CreateThread(t.Context(), "Lost")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.changeChat(t.Context(), lost.ID, func(c *chats.Chat) error {
		c.Task = &chats.Task{Parent: MainSession, Running: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		e.endLostTasks(t.Context())
	}
	msgs, _, _, _ = e.Messages(t.Context(), MainSession)
	n := 0
	for _, m := range msgs {
		if strings.Contains(m.Body, "Lost ran into a problem") {
			n++
		}
	}
	if n != 1 {
		t.Fatal("reported", n, "times")
	}
}

func TestFolderStartsChatsWithoutAsking(t *testing.T) {
	agentstest.Install(t)
	e := newTestEngine(t)
	useAgents(t, e, true)
	ctx := t.Context()
	root, unused := linkedProject(t, e, map[string]string{"a.txt": "old\n", "api/b.txt": "old\n"})
	project, err := e.WorkInFolder("demo", "api")
	if err != nil {
		t.Fatal(err)
	}
	began, err := e.CreateInFolder(ctx, "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.appendToChat(ctx, began.ID, luft.NewUserMessage("Hello")); err != nil {
		t.Fatal(err)
	}
	if err := e.SetFolderAuto(ctx, "demo", true); err != nil {
		t.Fatal(err)
	}
	inside, err := e.CreateInFolder(ctx, project.Name, "")
	if err != nil {
		t.Fatal(err)
	}
	if !e.Auto(ctx, unused) || !e.Auto(ctx, inside.ID) || e.Auto(ctx, began.ID) || e.Auto(ctx, MainSession) {
		t.Fatal("only chats that did not start yet follow the folder")
	}

	// A task from a general chat follows the folder. One from a chat there
	// follows that chat.
	model := cliChoice(e.Settings.Get(), "codex")
	stop := answer(t, e, yes)
	if _, err := e.startTask(ctx, MainSession, "demo", "Fix", "edit a.txt fixed", model, false); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if asked := stop(); len(asked) != 0 || contents(t, root, "a.txt") != "fixed\n" {
		t.Fatal(asked)
	}
	stop = answer(t, e, yes)
	if _, err := e.startTask(ctx, began.ID, "demo", "Fix", "edit a.txt again", model, false); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if asked := stop(); len(asked) != 1 {
		t.Fatal(asked)
	}

	// An empty chat takes on the setting of the folder it moves to.
	c, err := e.CreateThread(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]bool{"demo": true, "": false} {
		if err := e.FileChat(ctx, c.ID, folder); err != nil || e.Auto(ctx, c.ID) != want {
			t.Fatal(folder, err)
		}
	}
	if err := e.SetFolderAuto(ctx, "demo", false); err != nil || e.Auto(ctx, unused) || e.Auto(ctx, inside.ID) {
		t.Fatal(err)
	}
}

func TestTasksAreLimited(t *testing.T) {
	agentstest.Install(t)
	e := newTestEngine(t)
	useAgents(t, e, true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	e.mu.Lock()
	e.ctx = ctx
	e.mu.Unlock()
	model := cliChoice(e.Settings.Get(), "claude")
	for range maxTasks {
		if _, err := e.startTask(ctx, MainSession, "", "Wait", "hang", model, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.startTask(ctx, MainSession, "", "Wait", "hang", model, false); err == nil {
		t.Fatal("too many tasks")
	}
	cancel()
	e.Wait()
	if _, err := os.Stat(filepath.Join(e.DataDir, "chats.db")); err != nil {
		t.Fatal(err)
	}
}
