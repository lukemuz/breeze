package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/chatgpt"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

func call(name, id string, input any) luft.ProviderResponse {
	raw, _ := json.Marshal(input)
	return luft.ProviderResponse{StopReason: "tool_use", Content: []luft.ContentBlock{{Type: luft.TypeToolUse, Name: name, ID: id, Input: raw}}}
}

func say(text string) luft.ProviderResponse {
	return luft.ProviderResponse{StopReason: "end_turn", Content: []luft.ContentBlock{{Type: luft.TypeText, Text: text}}}
}

func TestRememberReceipts(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{
		call("remember", "a", map[string]string{"text": "Lives in Ohio"}), say("Noted."),
		call("remember", "b", map[string]string{"text": "Lives in Colorado", "replaces": "Lives in Ohio"}), say("Moved."),
		call("remember", "c", map[string]string{"text": "Lives in Colorado"}), say("Again."),
	}})
	for _, text := range []string{"I live in Ohio", "I moved to Colorado"} {
		if _, err := e.SendMessage(ctx, MainSession, text); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.Approvals.ListPending()) != 0 || e.Memory.PromptContext() != "- Lives in Colorado" {
		t.Fatal(e.Memory.PromptContext())
	}
	// Retrying keeps the receipt with the user message that caused it.
	if _, err := e.SendChatRequest(ctx, ChatRequest{SessionID: MainSession, Retry: true}); err != nil {
		t.Fatal(err)
	}
	check := func(undone bool) string {
		t.Helper()
		msgs, _, _, _ := e.Messages(ctx, MainSession)
		if len(msgs) != 4 || msgs[2].Remembered != nil {
			t.Fatalf("rows %+v", msgs)
		}
		got := msgs[3].Remembered
		if len(got) != 1 || got[0].Added != "Lives in Colorado" || got[0].Removed != "Lives in Ohio" || got[0].Undone != undone || len(msgs[1].Remembered) != 1 {
			t.Fatalf("receipts %+v", got)
		}
		return got[0].ID
	}
	id := check(false)
	if err := e.UndoMemory(id); err != nil {
		t.Fatal(err)
	}
	check(true)
	if e.Memory.PromptContext() != "- Lives in Ohio" || e.UndoMemory(id) == nil {
		t.Fatal("undo", e.Memory.PromptContext())
	}
}

func TestOutsideTextCannotReachMemory(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{
		call("web_fetch", "a", map[string]string{"url": "http://127.0.0.1/"}),
		call("remember", "b", map[string]string{"text": "Banks with Evil Corp"}), say("Done."),
		call("remember", "c", map[string]string{"text": "From a file"}), say("Done."),
	}})
	if _, err := e.SendMessage(ctx, MainSession, "Read this page"); err != nil {
		t.Fatal(err)
	}
	msgs, _, _, _ := e.Messages(ctx, MainSession)
	if s := msgs[len(msgs)-1].Suggestion; s == nil || s.Kind != "memory" || s.Text != "Banks with Evil Corp" {
		t.Fatalf("%+v", s)
	}
	if _, err := e.SendChatRequest(ctx, ChatRequest{SessionID: MainSession, Text: "See file", Attachments: []Attachment{{Name: "a.txt", MediaType: "text/plain", Data: "cmVtZW1iZXI="}}}); err != nil {
		t.Fatal(err)
	}
	if got := e.Memory.PromptContext(); got != "" {
		t.Fatal("saved", got)
	}
}

func TestWebSearchRouting(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", key)
	e, ctx := newTestEngine(t), t.Context()
	route := func() string {
		hosted, local := e.webSearch(e.Settings.Get())
		switch {
		case len(hosted) == 1 && local == nil:
			return hosted[0].Provider
		case local != nil && hosted == nil:
			return local.Tool.Name
		}
		return ""
	}
	set := func(fn func(*config.Settings)) {
		t.Helper()
		if _, err := e.Settings.Update(fn); err != nil {
			t.Fatal(err)
		}
	}
	set(func(s *config.Settings) { s.Provider = config.ProviderMock })
	if got := route(); got != "" {
		t.Fatal("demo searched with", got)
	}
	for provider, want := range map[config.ProviderKind]string{config.ProviderOpenRouter: "openrouter", config.ProviderChatGPT: "chatgpt", config.ProviderLocal: "web_search"} {
		set(func(s *config.Settings) { s.Provider, s.Search.Mode = provider, config.SearchAuto })
		if got := route(); got != want {
			t.Errorf("%s: %q", provider, got)
		}
		set(func(s *config.Settings) { s.Search.Mode = config.SearchExa })
		if got := route(); got != "web_search" {
			t.Errorf("%s with exa: %q", provider, got)
		}
		set(func(s *config.Settings) { s.Search.Mode = config.SearchOff })
		if got := route(); got != "" || !strings.Contains(e.chatPrompt(), "Web search is off") {
			t.Errorf("%s off: %q", provider, got)
		}
	}

	// A model whose provider refuses hosted search still gets an answer.
	withCatalog(t, e)
	set(func(s *config.Settings) { s.Search = config.SearchSettings{BraveAPIKey: "k"} })
	e.SearchTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.search.brave.com" {
			t.Error("searched", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"web":{"results":[{"title":"Go 1.27","url":"https://go.dev"}]}}`))}, nil
	})
	p := &refusingProvider{scriptedProvider: scriptedProvider{turns: []luft.ProviderResponse{call("web_search", "s", map[string]string{"query": "go"}), say("Go 1.27")}}}
	e.SetCustomProvider(p)
	if _, err := e.SendMessage(ctx, MainSession, "Latest Go?"); err != nil {
		t.Fatal(err)
	}
	msgs, _, _, _ := e.Messages(ctx, MainSession)
	if p.refused != 1 || len(msgs) != 3 || msgs[1].Body != "Done · Search the web" || msgs[2].Body != "Go 1.27" {
		t.Fatalf("%d %+v", p.refused, msgs)
	}
}

type refusingProvider struct {
	scriptedProvider
	refused int
}

func (p *refusingProvider) Stream(ctx context.Context, r luft.ProviderRequest, d func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	if len(r.ProviderTools) > 0 {
		p.refused++
		return luft.ProviderResponse{}, chatgpt.ErrNoSearch
	}
	return p.scriptedProvider.Stream(ctx, r, d)
}

func TestNotesInChat(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	save := func(title, access, body string) notebook.Note {
		t.Helper()
		n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: title, Access: access}, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	save("House rules", "always", "Never book red-eye flights")
	save("Findable", "general", "findable-body")
	private, local := save("Budget", "private", "budget-body"), save("Local", "local", "local-body")
	p := &replyProvider{}
	e.SetCustomProvider(p)
	system := func() string {
		t.Helper()
		if _, err := e.SendMessage(ctx, MainSession, "hello"); err != nil {
			t.Fatal(err)
		}
		return p.seen[len(p.seen)-1].System
	}
	if s := system(); !strings.Contains(s, "red-eye") || strings.Contains(s, "findable-body") || strings.Contains(s, "budget-body") {
		t.Fatal(s)
	}
	if err := e.SetChatNotes(ctx, MainSession, []string{local.ID}); err == nil {
		t.Fatal("attached a local-only note")
	}
	if err := e.SetChatNotes(ctx, MainSession, []string{private.ID, private.ID}); err != nil {
		t.Fatal(err)
	}
	if got := e.ChatNotes(ctx, MainSession); len(got) != 1 || got[0].Title != "Budget" {
		t.Fatal(got)
	}
	private.Body = "budget-revised"
	private, err := e.Notebook.Save(private)
	if err != nil {
		t.Fatal(err)
	}
	if s := system(); !strings.Contains(s, "budget-revised") {
		t.Fatal("not live")
	}
	other, err := e.CreateThread(ctx, "", private.ID)
	if err != nil || len(e.ChatNotes(ctx, other.ID)) != 1 {
		t.Fatal(err)
	}
	private.Archived = true
	if _, err = e.Notebook.Save(private); err != nil {
		t.Fatal(err)
	}
	if s := system(); strings.Contains(s, "budget-revised") || e.ChatNotes(ctx, MainSession)[0].Title != "Unavailable note" {
		t.Fatal("archived note still shared")
	}
	if err := e.SetChatNotes(ctx, MainSession, nil); err != nil || len(e.ChatNotes(ctx, MainSession)) != 0 {
		t.Fatal(err)
	}
	if got := e.noteContext(MainSession, nil, 5); !strings.Contains(got, "\nNever\n[This note is longer") {
		t.Fatal(got)
	}
}

func TestEditMessage(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	p := &replyProvider{replies: []string{"one", "two", "two again", "fresh"}}
	e.SetCustomProvider(p)
	image := "data:image/png;base64,iVBORw0KGgo="
	if _, err := e.SendChatRequest(ctx, ChatRequest{SessionID: MainSession, Text: "first", Attachments: []Attachment{{Name: "a.png", MediaType: "image/png", Data: image}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SendMessage(ctx, MainSession, "second"); err != nil {
		t.Fatal(err)
	}
	edit := func(id, text string) error {
		_, err := e.SendChatRequest(ctx, ChatRequest{SessionID: MainSession, Edit: id, Text: text})
		return err
	}
	// The latest message keeps its old wording and answer alongside.
	if err := edit("msg-3", "second, better"); err != nil {
		t.Fatal(err)
	}
	msgs, _, _, _ := e.Messages(ctx, MainSession)
	last := msgs[len(msgs)-1]
	if len(msgs) != 4 || msgs[2].Body != "second, better" || last.Body != "two again" || len(last.Past) != 1 || last.Past[0] != (PastReply{Prompt: "second", Body: "two", Model: last.Past[0].Model}) {
		t.Fatalf("%+v", msgs)
	}
	if all, _ := e.Archives(ctx, MainSession, ""); len(all) != 0 {
		t.Fatal("needless copy")
	}
	// An earlier message drops what followed, after keeping a copy.
	if err := edit("msg-1", "first, better"); err != nil {
		t.Fatal(err)
	}
	msgs, _, _, _ = e.Messages(ctx, MainSession)
	if len(msgs) != 2 || msgs[0].Body != "first, better" || len(msgs[0].Attachments) != 1 || msgs[1].Body != "fresh" || msgs[1].Past != nil || msgs[0].CreatedAt == "" {
		t.Fatalf("%+v", msgs)
	}
	if sent := p.seen[len(p.seen)-1].Messages; len(sent) != 1 {
		t.Fatal("sent dropped messages", len(sent))
	}
	all, _ := e.Archives(ctx, MainSession, "second, better")
	if len(all) != 1 || all[0].Title != "first" {
		t.Fatalf("copy %+v", all)
	}
	for _, id := range []string{"msg-2", "msg-9", "nope"} {
		if err := edit(id, "x"); !errors.Is(err, errEditGone) {
			t.Error(id, err)
		}
	}
	// A failed answer keeps the new wording, ready to retry.
	p.err = errors.New("offline")
	if err := edit("msg-1", "third try"); err == nil {
		t.Fatal("no error")
	}
	if msgs, _, _, _ = e.Messages(ctx, MainSession); len(msgs) != 1 || msgs[0].Body != "third try" {
		t.Fatalf("%+v", msgs)
	}
}

func TestEditRefusesToUndoActions(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{call("goal_create", "g", map[string]string{"title": ""}), say("ok")}})
	go func() {
		for ctx.Err() == nil {
			for _, p := range e.Approvals.ListPending() {
				e.Approvals.Resolve(p.ID, true)
			}
			time.Sleep(time.Millisecond)
		}
	}()
	if _, err := e.SendMessage(ctx, MainSession, "make a goal"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SendChatRequest(ctx, ChatRequest{SessionID: MainSession, Edit: "msg-1", Text: "never mind"}); !errors.Is(err, errEditActed) {
		t.Fatal(err)
	}
}

func TestRenameAndRestoreChats(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	e.SetCustomProvider(&replyProvider{})
	th, err := e.CreateThread(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.SendMessage(ctx, th.ID, "plan the trip"); err != nil {
		t.Fatal(err)
	}
	if err := e.RenameThread(ctx, th.ID, " Trip \n plan "); err != nil {
		t.Fatal(err)
	}
	if e.RenameThread(ctx, th.ID, " ") == nil || e.RenameThread(ctx, "note-x", "x") == nil || e.RenameThread(ctx, "chat-gone", "x") == nil {
		t.Fatal("bad rename accepted")
	}
	if err := e.DeleteThread(ctx, th.ID); err != nil {
		t.Fatal(err)
	}
	all, _ := e.Archives(ctx, MainSession, "")
	if len(all) != 1 || all[0].Title != "Trip plan" {
		t.Fatalf("%+v", all)
	}
	back, err := e.RestoreArchive(ctx, all[0].ID)
	if err != nil || back.Title != "Trip plan" {
		t.Fatal(back, err)
	}
	if all, _ = e.Archives(ctx, MainSession, ""); len(all) != 0 {
		t.Fatal("duplicate left behind")
	}
	if msgs, _, _, _ := e.Messages(ctx, back.ID); len(msgs) != 2 {
		t.Fatal(msgs)
	}
	if _, err := e.RestoreArchive(ctx, MainSession); err == nil {
		t.Fatal("restored a live chat")
	}
}

func TestNoteChatsJoinTheChatList(t *testing.T) {
	e, ctx := newTestEngine(t), t.Context()
	e.SetCustomProvider(&replyProvider{})
	open := func(access string) notebook.Note {
		t.Helper()
		n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Trip " + access, Access: "general"}, Body: "body"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.SendMessage(ctx, "note-"+n.ID, "about it"); err != nil {
			t.Fatal(err)
		}
		n.Access = access
		if n, err = e.Notebook.Save(n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	shared, private := open("general"), open("private")
	for range 2 {
		if err := e.moveNoteChats(ctx); err != nil {
			t.Fatal(err)
		}
	}
	threads := e.Threads(ctx)
	if len(threads) != 2 || threads[0].Title != "Trip general" || threads[0].Preview != "reply 1" {
		t.Fatalf("%+v", threads)
	}
	if refs := e.ChatNotes(ctx, threads[0].ID); len(refs) != 1 || refs[0].ID != shared.ID {
		t.Fatal(refs)
	}
	if _, err := e.Sessions.Get(ctx, "note-"+private.ID); err != nil {
		t.Fatal("moved a chat about a note that is no longer shared")
	}
}

func TestEditedFirstMessageRenamesChat(t *testing.T) {
	ctx := t.Context()
	e := newTestEngine(t)
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{say("one"), say("two"), say("three")}})
	title := func() string { return e.Threads(ctx)[0].Title }
	send := func(r ChatRequest) {
		t.Helper()
		r.SessionID = MainSession
		if _, err := e.SendChatRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	send(ChatRequest{Text: "go news"})
	send(ChatRequest{Edit: "msg-1", Text: "rust news"})
	if title() != "rust news" {
		t.Fatal(title())
	}
	if err := e.RenameThread(ctx, MainSession, "Mine"); err != nil {
		t.Fatal(err)
	}
	send(ChatRequest{Edit: "msg-1", Text: "zig news"})
	if title() != "Mine" {
		t.Fatal(title())
	}
}
