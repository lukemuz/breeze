package engine

import (
	"encoding/json"
	"testing"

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
		if err := e.appendToChat(ctx, MainSession, m); err != nil {
			t.Fatal(err)
		}
	}
	messages, _, _, _ := e.Messages(ctx, MainSession)
	if len(messages) != 3 || messages[0].Target != "g_123" || !messages[1].ToolError || messages[1].Target != "" || messages[2].Target != "week" {
		t.Fatalf("wrong activity links %+v", messages)
	}
}

func TestArchivesAreReadOnlyAndSearchable(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	for _, msg := range []string{"First decision", "Another choice"} {
		if err := e.appendToChat(ctx, MainSession, luft.NewUserMessage(msg)); err != nil {
			t.Fatal(err)
		}
		if err := e.ArchiveThread(ctx, MainSession); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.ArchiveThread(ctx, MainSession); err != nil {
		t.Fatal("archiving an empty chat", err)
	}
	if all, err := e.Archives(ctx, ""); err != nil || len(all) != 2 || all[0].Preview != "Another choice" {
		t.Fatalf("archives %v %v", all, err)
	}
	a, err := e.Archives(ctx, "DECISION")
	if err != nil || len(a) != 1 {
		t.Fatal(a, err)
	}
	id := a[0].ID
	if msgs, err := e.ArchiveMessages(ctx, id); err != nil || len(msgs) != 1 || msgs[0].Body != "First decision" {
		t.Fatal(msgs, err)
	}
	if _, err := e.ArchiveMessages(ctx, MainSession); err == nil {
		t.Fatal("read an active chat as an archive")
	}
	if e.StartChat(ctx, id, "edit") == nil || e.RenameThread(ctx, id, "x") == nil || e.ArchiveThread(ctx, id) == nil {
		t.Fatal("changed an archived chat")
	}
	// A report that arrives late stays with its chat.
	if err := e.appendToChat(ctx, id, luft.NewUserMessage("late report")); err != nil {
		t.Fatal(err)
	}
	if msgs, err := e.ArchiveMessages(ctx, id); err != nil || len(msgs) != 2 {
		t.Fatal(msgs, err)
	}
}
