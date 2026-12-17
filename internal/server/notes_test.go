package server_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/server"
)

// Exercise the same authenticated routes used by the UI, including a real
// async proposal and follow-up, without a socket or model dependency.
func TestNoteToApprovedTask(t *testing.T) {
	e, err := engine.New(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Settings.Update(func(s *config.Settings) { s.Provider = config.ProviderMock }); err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(e, server.Options{Token: testToken})
	if err != nil {
		t.Fatal(err)
	}
	call := func(path string, payload any, status int, dest any) {
		t.Helper()
		buf, _ := json.Marshal(payload)
		method := "POST"
		if payload == nil {
			method = "GET"
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(buf))
		if status != 401 {
			r.Header.Set("Authorization", "Bearer "+testToken)
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", path, w.Code, status, w.Body.String())
		}
		if dest != nil {
			if err := json.Unmarshal(w.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	call("/api/notes", nil, 401, nil)
	for _, route := range []string{"/api/accounts", "/api/projects", "/api/briefing"} {
		call(route, nil, 401, nil)
	}
	var note notebook.Note
	call("/api/notes", map[string]string{"title": "Release", "body": "Draft", "project": "Breeze"}, 200, &note)
	var ps []struct {
		ID, Name, Title string
		Version         int
	}
	call("/api/projects", nil, 200, &ps)
	if len(ps) != 1 || ps[0].Name != "Breeze" {
		t.Fatal(ps)
	}
	key := ps[0].ID
	ps[0].Title = "Breeze app"
	call("/api/projects", ps[0], 200, nil)
	call("/api/projects", ps[0], 409, nil)
	call("/api/projects", nil, 200, &ps)
	if len(ps) != 1 || ps[0].ID != key || ps[0].Title != "Breeze app" || ps[0].Name != "Breeze" {
		t.Fatal(ps)
	}
	call("/api/chat", map[string]string{"session_id": "note-" + note.ID, "message": "read this"}, 400, nil)
	input := map[string]any{"title": "Plan", "objective": "Make a checklist", "project": "Breeze", "note_id": note.ID, "tools": []string{}}
	call("/api/goals", input, 400, nil)
	note.Access = "selected"
	call("/api/notes", note, 200, &note)
	var created struct{ Goal goals.Goal }
	call("/api/goals", input, 200, &created)
	e.Runner.Wait()
	id := created.Goal.ID
	g, err := e.Goals.Get(id)
	if err != nil || g.Status != goals.StatusWaiting || g.Action == nil {
		t.Fatalf("%v %+v", err, g)
	}
	url := "/api/goals/" + id + "/actions/" + g.Action.ID
	call(url, map[string]any{}, 400, nil)
	call(url+"/revise", map[string]string{"input": "Bad\nTask"}, 409, nil)
	call(url+"/revise", map[string]string{"input": "Get a second quote"}, 200, nil)
	call(url, map[string]bool{"approved": true}, 409, nil)
	revised, _ := e.Goals.Get(id)
	if revised.Action.Previous != "Review Plan" || revised.Action.ID == g.Action.ID {
		t.Fatal(revised.Action)
	}
	url = "/api/goals/" + id + "/actions/" + revised.Action.ID
	call(url, map[string]bool{"approved": true}, 200, nil)
	e.Runner.Wait()
	call(url, map[string]bool{"approved": true}, 409, nil)
	var list []notebook.Note
	call("/api/notes", nil, 200, &list)
	if len(list) != 1 || len(list[0].Tasks) != 1 || list[0].Tasks[0].Text != "Get a second quote" {
		t.Fatalf("missing task %+v", list)
	}
	task := list[0].Tasks[0]
	path := "/api/notes/" + note.ID
	call(path+"/task", map[string]any{"revision": note.Revision, "line": task.Line, "done": true}, 409, nil)
	call(path+"/task", map[string]any{"revision": list[0].Revision}, 400, nil)
	call(path+"/task", map[string]any{"revision": list[0].Revision, "line": task.Line, "done": true}, 200, &note)
	if !note.Tasks[0].Done {
		t.Fatal("checkbox unchanged")
	}
	var versions []string
	call(path+"/history", nil, 200, &versions)
	if len(versions) != 3 {
		t.Fatalf("history %+v", versions)
	}
	var previous notebook.Note
	call(path+"/history/"+versions[0], nil, 200, &previous)
	if previous.Tasks[0].Done {
		t.Fatal("history was overwritten")
	}
	call("/api/goals/"+id+"/thread", map[string]string{"message": "new instructions"}, 202, nil)
	e.Runner.Wait()
}
