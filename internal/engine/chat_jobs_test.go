package engine

import (
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/workers"
	"github.com/lukemuz/luft"
)

func TestChatJobLiveAndSavedReceipt(t *testing.T) {
	e := newTestEngine(t)
	ctx := t.Context()
	const id = "job_012345abcdef"
	const receipt = "Dispatched background job " + id + " on Codex (read-only mode, in .)."
	turn := &chatTurn{}
	e.turns[MainSession] = turn
	rec := chatRecorder{engine: e, turn: turn, sessionID: MainSession}
	rec.Record(ctx, luft.Event{Type: luft.EventToolCallEnd, ToolName: "delegate_codex", ToolOutput: receipt})
	check := func(busy bool) {
		t.Helper()
		ms, running, _, _ := e.Messages(ctx, MainSession)
		if running != busy || len(ms) != 1 || ms[0].Role != "activity" || ms[0].Target != id || ms[0].ToolName != "delegate_codex" {
			t.Fatalf("unexpected dispatch: %+v, busy=%v", ms, running)
		}
	}
	check(true)
	call, result := storedExchange(luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{
		{Type: luft.TypeToolUse, ID: "call", Name: "delegate_codex"},
	}}, []luft.ToolResult{{ToolUseID: "call", Content: receipt}})
	for _, msg := range []luft.Message{call, result} {
		if err := e.appendToChat(ctx, MainSession, msg); err != nil {
			t.Fatal(err)
		}
	}
	check(true) // Snapshot between saving history and releasing the turn.
	delete(e.turns, MainSession)
	check(false)
	if ms, _, _, _ := e.Messages(ctx, "chat-012345abcdef"); len(ms) != 0 {
		t.Fatal("job appeared in another thread")
	}
	e.onWorkerJobDone(MainSession, "Codex", workers.Job{ID: id, Status: workers.JobDone, Summary: "test report"}, nil)
	report := e.BriefingReport(time.Now())
	if len(report.Items) != 1 || report.Items[0].Kind != "update" || report.Items[0].Detail != "Codex finished. test report" || report.Items[0].Chat != MainSession {
		t.Fatalf("expected one report from its chat: %+v", report.Items)
	}
}

func TestChatJobRequiresSuccessfulDispatch(t *testing.T) {
	e := newTestEngine(t)
	const receipt = "Dispatched background job job_012345abcdef on Codex"
	for _, tc := range []struct {
		name, output string
		failed       bool
	}{
		{"delegate_codex", "Worker request was not approved and was not executed", false},
		{"delegate_codex", receipt, true},
		{"delegate_codex", "Dispatched background job invalid on Codex", false},
		{"notebook_read", receipt, false},
	} {
		call := luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{
			{Type: luft.TypeToolUse, Name: tc.name, ID: "call"},
		}}
		result := luft.NewToolResultMessage([]luft.ToolResult{{ToolUseID: "call", Content: tc.output, IsError: tc.failed}})
		ms := e.flatten([]chats.Message{{Message: call}, {Message: result}}, nil)
		if len(ms) != 1 || ms[0].Target != "" {
			t.Fatalf("linked unrelated or unsuccessful tool: %+v", ms)
		}
	}
}
