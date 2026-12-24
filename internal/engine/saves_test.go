package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

// ask has the model make the given calls, one after another, and returns the
// changes shown under the reply.
func ask(t *testing.T, e *Engine, calls ...luft.ProviderResponse) []SavedChange {
	t.Helper()
	e.SetCustomProvider(&scriptedProvider{turns: append(calls, say("Done."))})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := e.SendMessage(ctx, MainSession, "please"); err != nil {
		t.Fatal(err)
	}
	rows, _, _, _ := e.Messages(ctx, MainSession)
	return rows[len(rows)-1].Saved
}

func undo(t *testing.T, e *Engine, s SavedChange) {
	t.Helper()
	if err := e.UndoSave(t.Context(), MainSession, s.ID); err != nil {
		t.Fatal(err)
	}
}

func onlyNote(t *testing.T, e *Engine) notebook.Note {
	t.Helper()
	all, err := e.Notebook.List()
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	return all[0]
}

type args = map[string]string

func TestNotesAreSavedWithUndo(t *testing.T) {
	e := newTestEngine(t)
	asked := false
	e.Approvals = approvals.NewBroker(func(approvals.Item) { asked = true })
	saved := ask(t, e,
		call(saveTool, "a", args{"title": "Groceries", "project": "Home", "text": "- [ ] Lemons\n- [ ] Rice"}))
	n := onlyNote(t, e)
	if asked || len(saved) != 1 || saved[0].Action != "Created" || saved[0].Target != n.ID || n.Access != "general" || n.Project != "Home" || len(n.Tasks) != 2 || n.SourceChat == "" {
		t.Fatal(asked, saved, n)
	}
	created := saved[0]
	saved = ask(t, e,
		call(saveTool, "b", args{"id": n.ID, "text": "- [ ] Tea"}),
		call(saveTool, "c", args{"id": n.ID, "before": "- [ ] Lemons", "text": ""}),
		call(saveTool, "d", args{"id": n.ID, "before": "- [ ] Rice", "text": "- [ ] Brown rice"}))
	if n = onlyNote(t, e); n.Body != "- [ ] Brown rice\n- [ ] Tea" || len(saved) != 3 {
		t.Fatalf("%q %+v", n.Body, saved)
	}
	// An earlier change can go while later ones stay.
	undo(t, e, saved[0])
	if n = onlyNote(t, e); n.Body != "- [ ] Brown rice\n" {
		t.Fatalf("%q", n.Body)
	}
	if e.UndoSave(t.Context(), MainSession, saved[0].ID) == nil || e.UndoSave(t.Context(), MainSession, "other") == nil {
		t.Fatal("undid twice")
	}
	undo(t, e, saved[2])
	// Nothing says where the removed line was, so this cannot be undone.
	if e.UndoSave(t.Context(), MainSession, saved[1].ID) == nil {
		t.Fatal("guessed")
	}
	undo(t, e, created)
	if n = onlyNote(t, e); !n.Archived || n.Access != "private" || n.Body != "- [ ] Rice\n" {
		t.Fatalf("%+v", n)
	}
	path := storedMessages(t, e, MainSession)
	if notice := undoneNotice(path); !strings.Contains(notice, `Created note "Groceries"`) || strings.Count(notice, "\n- ") != 3 {
		t.Fatal(notice)
	}
}

func TestUndoRestoresTheExactNote(t *testing.T) {
	e := newTestEngine(t)
	n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "List", Access: "general"}, Body: "a\nb\na b"})
	if err != nil {
		t.Fatal(err)
	}
	saved := ask(t, e,
		call(saveTool, "a", args{"id": n.ID, "before": "a\nb", "text": "b"}),
		call(saveTool, "b", args{"id": n.ID, "text": "b"}))
	undo(t, e, saved[1])
	undo(t, e, saved[0])
	if got := onlyNote(t, e); got.Body != n.Body {
		t.Fatalf("%q", got.Body)
	}
}

func TestSaveLimits(t *testing.T) {
	e := newTestEngine(t)
	private, _ := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Private"}, Body: "x"})
	calls := []luft.ProviderResponse{call(saveTool, "p", args{"id": private.ID, "text": "y"}), call(saveTool, "q", args{"title": "Empty", "text": " "})}
	for range 5 {
		for range 2 {
			calls = append(calls, call(saveTool, "s", args{"title": "New", "text": "y"}))
		}
	}
	if saved := ask(t, e, calls[:9]...); len(saved) != 7 {
		t.Fatal(len(saved))
	}
	if got, _ := e.Notebook.Get(private.ID); got.Body != "x" {
		t.Fatal("changed a private note")
	}
	e.turns[MainSession] = &chatTurn{cancel: func(error) {}, saves: make([]chats.Saved, maxSaves)}
	defer delete(e.turns, MainSession)
	if err := e.claimSave(t.Context(), MainSession); err == nil {
		t.Fatal("no limit")
	}
	if err := e.claimSave(t.Context(), "chat-other"); err == nil {
		t.Fatal("saved without a turn")
	}
}

// Text from the web may not reach every chat without the user's say.
func TestOutsideTextIsReviewedForEveryChat(t *testing.T) {
	for _, approve := range []bool{true, false} {
		e := newTestEngine(t)
		n, _ := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "House rules", Access: "always"}, Body: "Be kind"})
		asked := 0
		e.Approvals = approvals.NewBroker(func(item approvals.Item) {
			if item.Status != approvals.StatusPending {
				return
			}
			asked++
			edit := "Edited"
			if !approve {
				_, _ = e.Approvals.Resolve(item.ID, false)
			} else if _, err := e.Approvals.ResolveEdit(item.ID, true, &edit); err != nil {
				t.Error(err)
			}
		})
		if ask(t, e, call(saveTool, "a", args{"id": n.ID, "text": "Own words"})); asked != 0 {
			t.Fatal("asked for the user's own words")
		}
		saved := ask(t, e, call("web_fetch", "w", args{"url": "http://127.0.0.1:1/"}), call(saveTool, "b", args{"id": n.ID, "text": "From a page"}))
		got, _ := e.Notebook.Get(n.ID)
		if want := map[bool]string{true: "Be kind\nOwn words\nEdited", false: "Be kind\nOwn words"}[approve]; asked != 1 || got.Body != want || (len(saved) == 1) != approve {
			t.Fatalf("approve %v asked %d: %q %+v", approve, asked, got.Body, saved)
		}
	}
}

func TestArtifactsAreSavedWithUndo(t *testing.T) {
	e := newTestEngine(t)
	saved := ask(t, e, call("artifact_write", "a", args{"slug": "Bike Plan", "title": "Bikes", "html": "one"}))
	if len(saved) != 1 || saved[0].Kind != "artifact" || saved[0].Target != "bike-plan" || saved[0].Action != "Created" {
		t.Fatal(saved)
	}
	created := saved[0]
	saved = ask(t, e,
		call("artifact_read", "r", args{"slug": "bike-plan"}),
		call("artifact_write", "b", args{"slug": "bike-plan", "title": "Better bikes", "html": "two"}),
		call("artifact_edit", "c", map[string]any{"slug": "bike-plan", "edits": []args{{"before": "two", "after": "three"}}}),
		call("artifact_edit", "x", map[string]any{"slug": "bike-plan", "edits": []args{{"before": "gone", "after": "four"}}}),
		call("artifact_data_write", "d", args{"slug": "bike-plan", "data": `{"n":1}`}),
		call("artifact_data_write", "e", args{"slug": "missing", "data": `{"n":1}`}))
	if len(saved) != 3 {
		t.Fatalf("%+v", saved)
	}
	if e.UndoSave(t.Context(), MainSession, saved[0].ID) == nil {
		t.Fatal("lost a later change")
	}
	// Each part goes back separately, through more than one step.
	undo(t, e, saved[1])
	undo(t, e, saved[0])
	got, err := e.Artifacts.Get("bike-plan")
	data, _ := e.Artifacts.GetData("bike-plan")
	if err != nil || got.HTML != "one" || got.Title != "Bikes" || string(data) != `{"n":1}` {
		t.Fatal(got, string(data), err)
	}
	if versions, err := e.Artifacts.Versions("bike-plan"); err != nil || len(versions) != 5 || got.Chat != MainSession {
		t.Fatal("undone versions are gone", versions, got.Chat, err)
	}
	undo(t, e, saved[2])
	if data, _ = e.Artifacts.GetData("bike-plan"); string(data) != "{}" {
		t.Fatal(string(data))
	}
	undo(t, e, created)
	if _, err := e.Artifacts.Get("bike-plan"); err == nil {
		t.Fatal("still there")
	}
}

func TestModelKnowsTheOpenArtifact(t *testing.T) {
	e := newTestEngine(t)
	for slug, want := range map[string]bool{"focus-board": true, "missing": false, "": false} {
		if got := strings.Contains(e.openArtifact(slug), `last opened the artifact "Project progress" (slug: focus-board)`); got != want {
			t.Fatal(slug, got)
		}
	}
	p := &scriptedProvider{turns: []luft.ProviderResponse{say("Blue it is.")}}
	e.SetCustomProvider(p)
	if _, err := e.SendChatRequest(t.Context(), ChatRequest{Text: "make it blue", Artifact: "focus-board"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.systems[0], "last opened the artifact") {
		t.Fatal("not told")
	}
}

func TestRefreshHappensWhereTheArtifactWasMade(t *testing.T) {
	e := newTestEngine(t)
	e.SetCustomProvider(&scriptedProvider{})
	thread, err := e.CreateThread(t.Context(), "Trip")
	if err != nil {
		t.Fatal(err)
	}
	for chat, want := range map[string]string{thread.ID: thread.ID, "gone": MainSession, "": MainSession} {
		if _, err := e.Artifacts.Put(artifacts.Meta{Slug: "s" + chat, Title: "Trip", Chat: chat}, "x"); err != nil {
			t.Fatal(err)
		}
		got, err := e.RefreshArtifact(t.Context(), "s"+chat, "")
		if err != nil || got != want {
			t.Fatal(chat, got, err)
		}
		for e.SessionBusy(want) {
			time.Sleep(time.Millisecond)
		}
	}
}

func TestCheckSavesAndSaysSo(t *testing.T) {
	for _, quietly := range []bool{false, true} {
		e := newTestEngine(t)
		id := following(t, e, nil)
		end := say("Fares are $500. I added it to the list.")
		if quietly {
			// Even without a message, the change shows in the chat.
			end = call("stay_quiet", "q", args{"note": "Updated the list", "next": "6h"})
		}
		e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{call(saveTool, "n", args{"title": "Fares", "text": "$500"}), end}})
		e.tickAt(time.Now())
		rows, _, _, _ := e.Messages(t.Context(), id)
		if onlyNote(t, e); len(e.Approvals.ListPending()) != 0 || !getChat(t, e, id).Unread || len(rows) == 0 || len(rows[len(rows)-1].Saved) != 1 {
			t.Fatalf("quietly %v: %+v", quietly, rows)
		}
	}
}

func TestAllowToolForOneChat(t *testing.T) {
	e := newTestEngine(t)
	server, calls := setupMCP(t, e)
	write := server.Tools[1]
	asked := 0
	e.Approvals = approvals.NewBroker(func(item approvals.Item) {
		if item.Status == approvals.StatusPending {
			asked++
			if _, err := e.Approvals.Decide(item.ID, approvals.Decision{Approved: true, Always: true}); err != nil {
				t.Error(err)
			}
		}
	})
	send := func(session string) {
		t.Helper()
		e.SetCustomProvider(&toolSequence{steps: []string{write.ID}})
		if _, err := e.SendMessage(t.Context(), session, "Book it", write.ID); err != nil {
			t.Fatal(err)
		}
	}
	send(MainSession)
	send(MainSession)
	if asked != 1 || strings.Count(calls(), "reserve") != 2 || len(e.Allowed(t.Context(), MainSession)) != 1 {
		t.Fatal(asked, calls())
	}
	other, err := e.CreateThread(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	send(other.ID)
	if asked != 2 {
		t.Fatal("allowed in another chat")
	}
	if err := e.AskAgain(t.Context(), MainSession, write.ID); err != nil {
		t.Fatal(err)
	}
	send(MainSession)
	if asked != 3 {
		t.Fatal("still allowed")
	}
}
