package server_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/breeze/internal/notebook"
)

func TestChatAndMemoryEndpoints(t *testing.T) {
	e := newEnv(t)
	decode := func(r *http.Response, v any) {
		t.Helper()
		if err := json.NewDecoder(r.Body).Decode(v); err != nil {
			t.Fatal(err)
		}
	}
	want := func(code int, method, path string, body any) *http.Response {
		t.Helper()
		r := e.do(t, method, path, body)
		if r.StatusCode != code {
			t.Errorf("%s %s %v = %d, want %d", method, path, body, r.StatusCode, code)
		}
		return r
	}
	e.eng.SetCustomProvider(&morningModel{steps: []string{"remember"}, input: json.RawMessage(`{"text":"I prefer trains"}`)})
	want(200, "POST", "/api/chat", map[string]any{"message": "remember I prefer trains", "sync": true})
	var changes []memory.Change
	decode(want(200, "GET", "/api/memory/profile/changes", nil), &changes)
	st := e.state(t)
	if len(changes) != 1 || len(st.Memory) != 1 || st.Memory[0].Content != "- I prefer trains\n" || st.Messages[len(st.Messages)-1].Remembered[0].ID != changes[0].ID {
		t.Fatalf("%+v %+v", changes, st.Memory)
	}
	want(409, "PUT", "/api/memory/profile", map[string]string{"content": "x", "revision": "stale"})
	want(200, "POST", "/api/memory/profile/changes/"+changes[0].ID+"/undo", nil)
	want(409, "POST", "/api/memory/profile/changes/"+changes[0].ID+"/undo", nil)

	var note notebook.Note
	decode(want(200, "POST", "/api/notes", map[string]string{"title": "Trip", "body": "Lisbon"}), &note)
	want(200, "POST", "/api/chat/notes", map[string]any{"note_ids": []string{note.ID}})
	want(400, "POST", "/api/chat/notes", map[string]any{"note_ids": []string{"missing"}})
	if st = e.state(t); len(st.ChatNotes) != 1 || st.ChatNotes[0].Title != "Trip" {
		t.Fatalf("%+v", st.ChatNotes)
	}

	want(400, "POST", "/api/chat/edit", map[string]string{"text": "x"})
	want(400, "POST", "/api/chat/edit", map[string]string{"message_id": "msg-9", "text": "x"})
	asked := st.Messages[0].ID
	want(202, "POST", "/api/chat/edit", map[string]string{"message_id": asked, "text": "hello"})
	for e.state(t).ChatBusy {
		time.Sleep(time.Millisecond)
	}
	if v := e.state(t).Messages[0].Versions; v == nil || len(v.IDs) != 2 {
		t.Fatalf("%+v", v)
	}
	want(200, "POST", "/api/chat/version", map[string]string{"message_id": asked})
	want(404, "POST", "/api/chat/version", map[string]string{"message_id": "nope"})
	if got := e.state(t).Messages[0].Body; got != "remember I prefer trains" {
		t.Fatal(got)
	}

	var made struct{ Thread engine.Thread }
	decode(want(201, "POST", "/api/chat/threads", map[string]any{"note_ids": []string{note.ID}}), &made)
	want(200, "POST", "/api/chat", map[string]any{"session_id": made.Thread.ID, "message": "hi", "sync": true})
	want(200, "PATCH", "/api/chat/threads/"+made.Thread.ID, map[string]string{"title": "Lisbon"})
	want(400, "PATCH", "/api/chat/threads/"+made.Thread.ID, map[string]string{"title": ""})
	want(200, "DELETE", "/api/chat/threads/"+made.Thread.ID, nil)
	var all []engine.Archive
	decode(want(200, "GET", "/api/chat/archives", nil), &all)
	if len(all) != 1 || all[0].Title != "Lisbon" {
		t.Fatalf("%+v", all)
	}
	want(200, "POST", "/api/chat/archives/"+all[0].ID+"/restore", nil)
	want(404, "POST", "/api/chat/archives/"+all[0].ID+"/restore", nil)

	want(400, "POST", "/api/settings", map[string]any{"search": map[string]string{"mode": "brave"}})
	want(400, "POST", "/api/settings", map[string]any{"search": map[string]string{"mode": "bing"}})
	want(200, "POST", "/api/settings", map[string]any{"search": map[string]string{"mode": "off"}})
	if got := e.state(t).Settings.Search; got.Mode != "off" || got.HasBraveKey {
		t.Fatal(got)
	}
}
