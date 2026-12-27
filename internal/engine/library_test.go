package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/luft"
)

func TestLibraryGrants(t *testing.T) {
	e := newTestEngine(t)
	save := func(title, project, access string, archived bool) notebook.Note {
		n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: title, Access: access, Project: project, Archived: archived}, Body: "Commuting decision " + title})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	visible := save("Station", "Trip", "general", false)
	p, err := e.Projects.Save(projects.Project{Name: "Trip", Title: "Travel", Apps: []string{"hidden-app"}})
	if err != nil {
		t.Fatal(err)
	}
	hidden := save("hidden", "hidden project", "local", false)
	if err := e.FileChat(t.Context(), MainSession, "Trip"); err != nil {
		t.Fatal(err)
	}
	ts := e.buildChatToolset(MainSession, e.Settings.Get()).Dispatch()
	for _, b := range e.libraryBindings(MainSession) {
		if !b.Meta.ReadOnly || ts[b.Tool.Name] == nil {
			t.Fatal(b.Tool.Name)
		}
	}
	check := func(name, input, want string) {
		t.Helper()
		got, err := ts[name](t.Context(), json.RawMessage(input))
		if err != nil || !strings.Contains(got, want) || strings.Contains(got, "hidden") {
			t.Fatalf("%s: %q %v", name, got, err)
		}
	}
	denied := func(n notebook.Note) {
		t.Helper()
		if got, err := ts["notebook_read"](t.Context(), []byte(`{"id":"`+n.ID+`"}`)); err == nil || got != "" {
			t.Fatalf("read %q: %v", got, err)
		}
	}
	denied(hidden)
	for _, access := range []string{"private", "selected", "local", "general"} {
		denied(save("hidden "+access, "Trip", access, access == "general"))
	}
	check("notebook_search", `{"query":"COMMUTING"}`, visible.ID)
	check("notebook_read", `{"id":"`+visible.ID+`"}`, "Commuting decision")
	check("project_search", "{}", p.Title)
	check("project_read", `{"id":"`+p.ID+`"}`, visible.ID)
	visible.Access = "private"
	if _, err := e.Notebook.Save(visible); err != nil {
		t.Fatal(err)
	}
	denied(visible)
	if got, err := ts["project_read"](t.Context(), []byte(`{"id":"`+p.ID+`"}`)); err == nil || got != "" {
		t.Fatalf("revoked project %q", got)
	}
	// What a model looked up stays in the conversation, so it can go on from
	// it. Only the text of a save is left out, because the note may say more.
	result := []luft.ToolResult{{ToolUseID: "read", Content: "raw data"}, {ToolUseID: "save", Content: "Saved"}}
	request := luft.Message{Content: []luft.ContentBlock{{ID: "read", Name: "notebook_read", Input: json.RawMessage(`{"id":"note-name"}`)}, {ID: "save", Name: saveTool, Input: json.RawMessage(`{"text":"draft"}`)}}}
	stored, saved := storedExchange(request, result)
	if string(stored.Content[0].Input) != `{"id":"note-name"}` || saved.Content[0].Content != "raw data" || string(stored.Content[1].Input) != "{}" {
		t.Fatal("incorrect history", stored, saved)
	}
}
