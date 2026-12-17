package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/goals"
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
	if _, err = e.Goals.Create(goals.Goal{Objective: "hidden objective", Title: "hidden goal", Project: "Trip", NoteID: hidden.ID}); err != nil {
		t.Fatal(err)
	}
	ts := e.buildChatToolset(MainSession, e.Settings.Get()).Dispatch()
	limited := e.buildChatToolset("note-"+visible.ID, e.Settings.Get()).Dispatch()
	for _, b := range e.libraryBindings() {
		if !b.Meta.ReadOnly || ts[b.Tool.Name] == nil || limited[b.Tool.Name] != nil {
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
	result := []luft.ToolResult{{ToolUseID: "read", Content: "raw data"}}
	request := luft.Message{Content: []luft.ContentBlock{{ID: "read", Name: "notebook_read", Input: json.RawMessage(`{"id":"note-name"}`)}}}
	redacted, saved := storedExchange(request, result)
	if string(redacted.Content[0].Input) != "{}" || string(request.Content[0].Input) == "{}" {
		t.Fatal("incorrect lookup redaction")
	}
	if saved.Content[0].Content == "raw data" || result[0].Content != "raw data" {
		t.Fatal("incorrect history redaction")
	}
}

func TestReviewDecisionAndFollowUp(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	ts := e.buildChatToolset(MainSession, e.Settings.Get()).Dispatch()
	if e.buildChatToolset("note-other", e.Settings.Get()).Dispatch()["notebook_propose"] != nil {
		t.Fatal("note session can change unrelated notes")
	}
	approved := false
	var edit *string
	var beforeApprove func()
	e.Approvals = approvals.NewBroker(func(item approvals.Item) {
		if item.Status != approvals.StatusPending {
			return
		}
		if beforeApprove != nil {
			beforeApprove()
		}
		if _, err := e.Approvals.ResolveEdit(item.ID, approved, edit); err != nil {
			t.Fatal(err)
		}
	})
	create := []byte(`{"title":"Why we chose Denver","project":"Move","text":"More space"}`)
	if _, err := ts["notebook_propose"](ctx, create); err == nil {
		t.Fatal("ignored denial")
	}
	if all, err := e.Notebook.List(); err != nil || len(all) != 0 {
		t.Fatal("wrote without approval")
	}
	approved = true
	revised := "Close to family\n- [ ] Book a tour @2027-04-02"
	edit = &revised
	if _, err := ts["notebook_propose"](ctx, create); err != nil {
		t.Fatal(err)
	}
	all, err := e.Notebook.List()
	if err != nil || len(all) != 1 || all[0].Body != revised || all[0].Access != "general" || all[0].Project != "Move" || len(all[0].Tasks) != 1 {
		t.Fatal(all, err)
	}
	edit = nil
	id := all[0].ID
	patch := []byte(`{"id":"` + id + `","before":"- [ ] Book a tour","text":"- [x] Book a tour"}`)
	if _, err := ts["notebook_propose"](ctx, patch); err != nil {
		t.Fatal(err)
	}
	saved, err := e.Notebook.Get(id)
	if err != nil || !saved.Tasks[0].Done || !strings.HasPrefix(saved.Body, "Close to family") {
		t.Fatal(saved, err)
	}
	if versions, err := e.Notebook.History(id); err != nil || len(versions) != 1 {
		t.Fatal("missing before image", err)
	}
	goal := []byte(`{"note_id":"` + id + `","title":"Move","objective":"Review this decision","tools":[]}`)
	if _, err := ts["goal_create"](ctx, goal); err != nil {
		t.Fatal(err)
	}
	if gs := e.Goals.List(); len(gs) != 1 || gs[0].NoteID != id || gs[0].Project != "Move" {
		t.Fatal(gs)
	}
	goalID := e.Goals.List()[0].ID
	if listed, err := ts["goal_list"](ctx, []byte("{}")); err != nil || !strings.Contains(listed, goalID) {
		t.Fatal("lost linked goal", err)
	}
	if _, err := ts["goal_update"](ctx, []byte(`{"id":"`+goalID+`","status":"paused"}`)); err != nil {
		t.Fatal("cannot pause", err)
	}
	beforeApprove = func() {
		saved.Access = "private"
		if _, err := e.Notebook.Save(saved); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ts["notebook_propose"](ctx, []byte(`{"id":"`+id+`","text":"do not append"}`)); err == nil {
		t.Fatal("ignored revocation during approval")
	}
	if got, err := e.Notebook.Get(id); err != nil || got.Body != saved.Body || got.Access != "private" {
		t.Fatal("clobbered newer revision")
	}
	beforeApprove = nil
	if listed, err := ts["goal_list"](ctx, []byte("{}")); err != nil || strings.Contains(listed, goalID) {
		t.Fatal("revealed goal after revocation")
	}
	if _, err := ts["goal_create"](ctx, goal); err == nil {
		t.Fatal("linked a private note")
	}
	if _, err := ts["notebook_propose"](ctx, patch); err == nil {
		t.Fatal("edited private note")
	}
}
