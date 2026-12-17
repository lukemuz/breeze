package engine

import (
	"encoding/json"
	"testing"

	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

func TestConversationLinksOnlySuccessfulChanges(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	use := luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{
		{Type: luft.TypeToolUse, ID: "create", Name: "goal_create", Input: json.RawMessage(`{"title":"Review"}`)},
		{Type: luft.TypeToolUse, ID: "declined", Name: "artifact_write", Input: json.RawMessage(`{"slug":"unrelated"}`)},
		{Type: luft.TypeToolUse, ID: "saved", Name: "artifact_data_write", Input: json.RawMessage(`{"slug":"week"}`)},
	}}
	result := luft.NewToolResultMessage([]luft.ToolResult{
		{ToolUseID: "saved", Content: "Updated data"},
		{ToolUseID: "declined", Content: "denied", IsError: true},
		{ToolUseID: "create", Content: `Created goal g_123 "Review" (checks every 1h).`},
	})
	for _, m := range []luft.Message{use, result} {
		if err := e.appendToSession(ctx, MainSession, m); err != nil {
			t.Fatal(err)
		}
	}
	messages, _, _, _ := e.Messages(ctx, MainSession)
	if len(messages) != 3 || messages[0].Target != "g_123" || !messages[1].ToolError || messages[1].Target != "" || messages[2].Target != "week" {
		t.Fatalf("wrong activity links %+v", messages)
	}
}

func TestArchiveScopeSearchAndResume(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Meeting", Access: "general"}})
	if err != nil {
		t.Fatal(err)
	}
	session := "note-" + n.ID
	for _, msg := range []string{"First decision", "Another choice"} {
		if err = e.appendToSession(ctx, session, luft.NewUserMessage(msg)); err != nil {
			t.Fatal(err)
		}
		if err = e.ClearSession(ctx, session); err != nil {
			t.Fatal(err)
		}
	}
	if all, err := e.Archives(ctx, session, ""); err != nil || len(all) != 2 {
		t.Fatalf("archives %v %v", all, err)
	}
	if all, err := e.Archives(ctx, MainSession, ""); err != nil || len(all) != 0 {
		t.Fatalf("cross-session search %v %v", all, err)
	}
	a, err := e.Archives(ctx, session, "DECISION")
	if err != nil || len(a) != 1 {
		t.Fatal(a, err)
	}
	id := a[0].ID
	if _, err := e.ArchiveMessages(ctx, MainSession, id); err == nil {
		t.Fatal("cross-session view")
	}
	if err = e.StartChat(ctx, id, "edit"); err == nil {
		t.Fatal("mutated archive directly")
	}
	if err = e.appendToSession(ctx, session, luft.NewUserMessage("displaced")); err != nil {
		t.Fatal(err)
	}
	if err = e.ResumeArchive(ctx, session, id); err != nil {
		t.Fatal(err)
	}
	msgs, _, _, _ := e.Messages(ctx, session)
	if len(msgs) != 1 || msgs[0].Body != "First decision" {
		t.Fatal(msgs)
	}
	if all, err := e.Archives(ctx, session, "displaced"); err != nil || len(all) != 1 {
		t.Fatal("lost active session")
	}
	n.Access = "private"
	if _, err = e.Notebook.Save(n); err != nil {
		t.Fatal(err)
	}
	if err = e.ResumeArchive(ctx, session, id); err == nil {
		t.Fatal("resumed revoked note")
	}
	if _, err = e.ArchiveMessages(ctx, session, id); err == nil {
		t.Fatal("read revoked note")
	}
}

func TestLegacyArchiveIsLabeledAndScoped(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	old := &luft.Session{ID: "archive-20261201-111213", History: []luft.Message{luft.NewUserMessage("older decision")}}
	if err := e.Sessions.Create(ctx, old); err != nil {
		t.Fatal(err)
	}
	rows, err := e.Archives(ctx, MainSession, "older")
	if err != nil || len(rows) != 1 || !rows[0].Legacy {
		t.Fatal(rows, err)
	}
	if _, err = e.ArchiveMessages(ctx, "elsewhere", old.ID); err == nil {
		t.Fatal("cross-session access")
	}
	if err = e.ResumeArchive(ctx, MainSession, old.ID); err != nil {
		t.Fatal(err)
	}
	if err = e.ClearSession(ctx, old.ID); err == nil {
		t.Fatal("archive mutated directly")
	}
}
