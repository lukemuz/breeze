package engine

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

func TestSearchGeneralConversations(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	thread, err := e.CreateThread(ctx, "Flight plans")
	if err != nil {
		t.Fatal(err)
	}
	add := func(id string, msg luft.Message) {
		t.Helper()
		if err := e.appendToSession(ctx, id, msg); err != nil {
			t.Fatal(err)
		}
	}
	add(MainSession, luft.NewUserMessage("CABIN near the blue lake"))
	add(thread.ID, luft.NewUserMessage("Which one?"))
	add(thread.ID, luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{{Type: luft.TypeText, Text: strings.Repeat("☀", 350) + " Blue Lake cabin near Zürich"}}})
	add(thread.ID, luft.NewUserMessage("Sounds good"))
	add("note-secret", luft.NewUserMessage("excluded text"))
	add("custom", luft.NewUserMessage("excluded text"))
	add(MainSession, luft.NewToolResultMessage([]luft.ToolResult{{ToolUseID: "x", Content: "excluded text"}}))
	add(MainSession, luft.NewUserMessage(attachmentMark+"file: receipts.txt"+attachmentClose+"excluded text"))
	if err := e.ClearSession(ctx, "custom"); err != nil {
		t.Fatal(err)
	}
	lookup := func(q ConversationQuery, limit int) ConversationPage {
		t.Helper()
		p, err := e.SearchConversations(ctx, q, limit)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if len(lookup(ConversationQuery{Query: "excluded"}, 10).Hits) != 0 {
		t.Fatal("private data matched")
	}
	q := ConversationQuery{Query: `"blue lake" cabin`, From: time.Now().AddDate(0, 0, -1).Format(time.DateOnly)}
	p := lookup(q, 1)
	if len(p.Hits) != 1 || p.Next != 1 {
		t.Fatal(p)
	}
	h := p.Hits[0]
	if h.Title != "Flight plans" || h.Approximate || h.Before != "Which one?" || h.After != "Sounds good" || !strings.Contains(h.Snippet, "Zürich") {
		t.Fatal(h)
	}
	q.Offset = p.Next
	if p = lookup(q, 1); len(p.Hits) != 1 || p.Hits[0].Role != "user" {
		t.Fatal(p)
	}
	if len(lookup(ConversationQuery{Query: `"lake blue"`}, 10).Hits) != 0 {
		t.Fatal("phrase order lost")
	}
	if len(lookup(ConversationQuery{Query: "cabin", To: "2020-01-01"}, 10).Hits) != 0 {
		t.Fatal("date filter ignored")
	}
	if _, err = e.SearchConversations(ctx, ConversationQuery{Query: "cabin", From: "bad"}, 10); err != ErrQuery {
		t.Fatal(err)
	}
	ref := strings.TrimPrefix(h.Link, "#conversation=")
	check := func(id string) {
		t.Helper()
		view, err := e.Conversation(ctx, ref)
		if err != nil || view.Match != "msg-2" || view.Thread != id || len(view.Messages) != 3 {
			t.Fatal(view, err)
		}
	}
	check(thread.ID)
	if err = e.DeleteThread(ctx, thread.ID); err != nil {
		t.Fatal(err)
	}
	check("")
	p = lookup(ConversationQuery{Query: "ZÜRICH"}, 10)
	if len(p.Hits) != 1 || !p.Hits[0].Archived {
		t.Fatal(p)
	}
	as, err := e.Archives(ctx, MainSession, "Zürich")
	if err != nil || len(as) != 1 {
		t.Fatal(as, err)
	}
	if err = e.ResumeArchive(ctx, MainSession, as[0].ID); err != nil {
		t.Fatal(err)
	}
	check(MainSession)
	if len(lookup(ConversationQuery{Query: "Zürich"}, 10).Hits) != 1 {
		t.Fatal("duplicate resumed match")
	}
	bind := e.buildChatToolset(MainSession, e.Settings.Get()).Dispatch()
	raw, err := bind["conversation_search"](ctx, json.RawMessage(`{"query":"Zürich"}`))
	if err != nil || !strings.Contains(raw, h.Link) {
		t.Fatal(raw, err)
	}
	for _, name := range []string{"conversation_search", "suggest_save"} {
		if e.buildChatToolset("note-secret", e.Settings.Get()).Dispatch()[name] != nil {
			t.Fatal("leaked general tool", name)
		}
	}
}

func TestOptionalSuggestions(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	offer := func(in Suggestion) *Suggestion {
		t.Helper()
		data, _ := json.Marshal(in)
		// A fact found while reading outside sources is offered, not saved.
		name, first := "suggest_save", "conversation_search"
		if in.Kind == "memory" {
			name, first = "remember", "web_fetch"
		}
		e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{
			{StopReason: "tool_use", Content: []luft.ContentBlock{{Type: luft.TypeToolUse, Name: first, ID: "f", Input: []byte(`{}`)}}},
			{StopReason: "tool_use", Content: []luft.ContentBlock{{Type: luft.TypeToolUse, Name: name, ID: "s", Input: data}}},
			{StopReason: "end_turn", Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "Here is a reply."}}},
		}})
		if _, err := e.SendMessage(ctx, MainSession, "A new fact"); err != nil {
			t.Fatal(err)
		}
		msgs, busy, _, _ := e.Messages(ctx, MainSession)
		if busy || len(e.Approvals.ListPending()) != 0 {
			t.Fatal("suggestion blocked chat")
		}
		return msgs[len(msgs)-1].Suggestion
	}
	preference := Suggestion{Kind: "memory", Text: "Prefers rail travel"}
	s := offer(preference)
	if s == nil || strings.Contains(e.Memory.PromptContext(), s.Text) {
		t.Fatal("missing or automatically saved", s)
	}
	if err := e.ResolveSuggestion(ctx, MainSession, s.ID, "", false); err != nil {
		t.Fatal(err)
	}
	if err := e.ResolveSuggestion(ctx, MainSession, s.ID, s.Text, true); err == nil {
		t.Fatal("dismissal replay")
	}
	if repeat := offer(preference); repeat != nil {
		t.Fatal("repeated dismissed suggestion")
	}
	s = offer(Suggestion{Kind: "memory", Text: "Prefers aisle seats"})
	if s == nil {
		t.Fatal("missing profile suggestion")
	}
	if err := e.ResolveSuggestion(ctx, MainSession, s.ID, "Prefers window seats", true); err != nil {
		t.Fatal(err)
	}
	if body := e.Memory.PromptContext(); !strings.Contains(body, "window seats") || strings.Contains(body, "aisle seats") {
		t.Fatal(body)
	}
	s = offer(Suggestion{Kind: "note", Title: "Travel plan", Project: "Travel", Text: "Decided to travel by rail."})
	if s == nil {
		t.Fatal("missing note suggestion")
	}
	if notes, _ := e.Notebook.List(); len(notes) != 0 {
		t.Fatal("saved without approval")
	}
	if err := e.ResolveSuggestion(ctx, MainSession, s.ID, s.Text, true); err != nil {
		t.Fatal(err)
	}
	notes, _ := e.Notebook.List()
	if len(notes) != 1 || notes[0].Access != "general" || notes[0].Project != "Travel" {
		t.Fatal(notes)
	}
	n := notes[0]
	if _, err := e.Conversation(ctx, n.SourceChat); err != nil {
		t.Fatal(err)
	}
	s = offer(Suggestion{Kind: "note", NoteID: n.ID, Text: "Travel after June."})
	if s == nil {
		t.Fatal("missing append")
	}
	n.Access = "private"
	if _, err := e.Notebook.Save(n); err != nil {
		t.Fatal(err)
	}
	if err := e.ResolveSuggestion(ctx, MainSession, s.ID, s.Text, true); err != notebook.ErrConflict {
		t.Fatal(err)
	}
	if s := offer(Suggestion{Kind: "note", NoteID: n.ID, Text: "another append"}); s != nil {
		t.Fatal("offered change to private note")
	}
}
