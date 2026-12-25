package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
	"github.com/lukemuz/luft/stores"
)

// Chats used to be one file each, with details keyed by message position.
func TestImportsOldChats(t *testing.T) {
	data, work, ctx := t.TempDir(), t.TempDir(), t.Context()
	e, err := New(data, work)
	if err != nil {
		t.Fatal(err)
	}
	var notes [2]notebook.Note
	for i, access := range []string{"general", "private"} {
		if notes[i], err = e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Trip " + access, Access: access}, Body: "body"}); err != nil {
			t.Fatal(err)
		}
	}
	e.Chats.Close()
	if err := os.Remove(filepath.Join(data, "chats.db")); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(data, "sessions")
	old, err := stores.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	const at = "2026-03-04T05:06:07Z"
	text := func(role, s string) luft.Message {
		return luft.Message{Role: role, Content: []luft.ContentBlock{{Type: luft.TypeText, Text: s}}}
	}
	save := func(id string, state map[string]any, history ...luft.Message) {
		t.Helper()
		s := &luft.Session{ID: id, History: history}
		for k, v := range state {
			if err := luft.SetState(s, k, v); err != nil {
				t.Fatal(err)
			}
		}
		if err := old.Create(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	model := ModelChoice{Provider: "openrouter", Model: "a/b"}
	talk := []luft.Message{text("user", "one"), text("assistant", "first"), text("user", "two, better"), text("assistant", "now")}
	times := []string{at, at, at, "2026-03-04T05:07:00Z"}
	save("main", map[string]any{
		"message_times": times, "updated_at": times[3], "title": "one", "model": model, "notes": []string{notes[0].ID},
		"models":     map[string]ModelChoice{"msg-4": model},
		"condensed":  map[string]any{"through": 2, "text": "summary"},
		"remembered": map[string][]memory.Change{"msg-3": {{ID: "c1"}}},
		"past_replies": map[string]any{"msg-3": []map[string]any{
			{"prompt": "two", "body": "before"}, {"body": "earlier", "model": model},
		}},
	}, talk...)
	save("chat-abc", map[string]any{"title": "My name", "updated_at": at}, text("user", "hello"))
	// Old copies share their messages with the live chat.
	save("archive-20260301-101112.123456789", map[string]any{"message_times": times[:2], "source": "main", "title": "one"}, talk[:2]...)
	save("note-"+notes[0].ID, nil, text("user", "about it"))
	save("note-"+notes[1].ID, nil, text("user", "secret"))
	save("chat-empty", nil)

	if e, err = New(data, work); err != nil {
		t.Fatal(err)
	}
	msgs, _, _, _ := e.Messages(ctx, MainSession)
	if len(msgs) != 4 || msgs[0].CreatedAt != at || msgs[2].Body != "two, better" || len(msgs[2].Versions.IDs) != 2 || msgs[2].Versions.Current != 1 ||
		len(msgs[2].Replies.IDs) != 2 || msgs[2].Replies.Current != 1 || *msgs[3].Model != model || len(msgs[3].Remembered) != 1 {
		t.Fatalf("%+v", msgs)
	}
	// Notes link to messages with the old IDs.
	if msgs[2].ID != briefing.Key("chat", "one", at, "msg-3", "user", "two, better", at) {
		t.Fatal("link changed")
	}
	c, err := e.Chats.Get(ctx, MainSession)
	if err != nil || c.Title != "" || c.Name() != "one" || c.Model != model || c.Condensed.Through != msgs[1].ID || c.Updated.Format(time.RFC3339) != times[3] {
		t.Fatalf("%+v %v", c, err)
	}
	for id, want := range map[string][2]string{msgs[2].Versions.IDs[0]: {"two", "before"}, msgs[2].Replies.IDs[0]: {"two, better", "earlier"}} {
		if err := e.ShowVersion(ctx, MainSession, id); err != nil {
			t.Fatal(err)
		}
		if got, _, _, _ := e.Messages(ctx, MainSession); got[2].Body != want[0] || got[3].Body != want[1] {
			t.Fatalf("%+v", got)
		}
	}
	list := e.Threads(ctx)
	if len(list) != 3 {
		t.Fatalf("%+v", list)
	}
	titles := map[string]string{}
	for _, th := range list {
		titles[th.Title] = th.ID
	}
	if titles["My name"] != "chat-abc" || len(e.ChatNotes(ctx, titles["Trip general"])) != 1 {
		t.Fatal(titles)
	}
	if all, _ := e.Archives(ctx, ""); len(all) != 1 || all[0].CreatedAt.Format(time.DateOnly) != "2026-03-01" {
		t.Fatalf("%+v", all)
	}
	if _, err := os.Stat(filepath.Join(dir+"-imported", "main.json")); err != nil {
		t.Fatal("no backup", err)
	}
	// Starting again changes nothing.
	e.Chats.Close()
	if e, err = New(data, work); err != nil || len(e.Threads(ctx)) != 3 {
		t.Fatal(err)
	}
}
