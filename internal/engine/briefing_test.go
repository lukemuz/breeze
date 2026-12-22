package engine

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

type scriptedProvider struct {
	mu    sync.Mutex
	turns []luft.ProviderResponse
}

func (p *scriptedProvider) Call(_ context.Context, _ luft.ProviderRequest) (luft.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.turns) == 0 {
		return luft.ProviderResponse{StopReason: "end_turn"}, nil
	}
	r := p.turns[0]
	p.turns = p.turns[1:]
	return r, nil
}

func (p *scriptedProvider) Stream(ctx context.Context, req luft.ProviderRequest, onDelta func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	r, err := p.Call(ctx, req)
	if err == nil && onDelta != nil {
		for _, b := range r.Content {
			if b.Type == luft.TypeText {
				onDelta(b)
			}
		}
	}
	return r, err
}

func TestBriefingReadPrivacyAndFiltering(t *testing.T) {
	e := newTestEngine(t)
	today := time.Now().Format("2006-01-02")

	shared, err := e.Notebook.Save(notebook.Note{
		Metadata: notebook.Metadata{Title: "Move Plan", Access: "general", Project: "Move"},
		Body:     "- [ ] Call movers @" + today + "\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Notebook.Save(notebook.Note{
		Metadata: notebook.Metadata{Title: "Private Notes", Access: "private"},
		Body:     "- [ ] Secret medical bill @" + today + "\n",
	}); err != nil {
		t.Fatal(err)
	}

	pubGoal, err := e.Goals.Create(goals.Goal{
		Title:     "Bike watch",
		Objective: "Track bike deals",
		Tools:     []string{goals.ToolWeb},
		CreatedBy: "assistant",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Goals.Update(pubGoal.ID, func(g *goals.Goal) error {
		g.Status = goals.StatusNeedsUser
		g.Question = "Is $600 still your delivered cap?"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	privGoal, err := e.Goals.Create(goals.Goal{
		Title:     "Private tax review",
		Objective: "Inspect local tax folder",
		Profile:   "local",
		Tools:     []string{goals.ToolMemory},
		CreatedBy: "user",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Goals.Update(privGoal.ID, func(g *goals.Goal) error {
		g.Status = goals.StatusNeedsUser
		g.Question = "Secret tax question"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	ts := e.buildChatToolset(MainSession, e.Settings.Get()).Dispatch()
	if ts["briefing_read"] == nil {
		t.Fatal("briefing_read missing from MainSession")
	}
	if e.buildChatToolset("note-"+shared.ID, e.Settings.Get()).Dispatch()["briefing_read"] != nil {
		t.Fatal("briefing_read leaked into note session")
	}

	raw, err := ts["briefing_read"](t.Context(), []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var got chatBriefingResult
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, "Call movers") || !strings.Contains(raw, "Is $600 still your delivered cap?") {
		t.Fatalf("missing permitted briefing items: %s", raw)
	}
	if strings.Contains(raw, "Secret medical bill") || strings.Contains(raw, "Private tax review") || strings.Contains(raw, "Secret tax question") {
		t.Fatalf("leaked private items into briefing_read: %s", raw)
	}
	if got.HiddenCount < 2 || got.HiddenDecisions < 1 {
		t.Fatalf("expected hidden counts for private task and goal, got %+v", got)
	}

	// Revoking note access immediately removes its task from briefing_read.
	shared.Access = "private"
	if _, err := e.Notebook.Save(shared); err != nil {
		t.Fatal(err)
	}
	raw2, err := ts["briefing_read"](t.Context(), []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw2, "Call movers") {
		t.Fatalf("revoked note task still visible: %s", raw2)
	}

	// Verify storedExchange redacts both briefing_read and goal_read.
	for _, tool := range []string{"briefing_read", "goal_read"} {
		req := luft.Message{Content: []luft.ContentBlock{{ID: "c1", Name: tool, Input: json.RawMessage(`{"id":"g_123"}`)}}}
		res := []luft.ToolResult{{ToolUseID: "c1", Content: "sensitive snapshot"}}
		redacted, saved := storedExchange(req, res)
		if string(redacted.Content[0].Input) != "{}" || saved.Content[0].Content == "sensitive snapshot" {
			t.Fatalf("%s was not redacted in storedExchange", tool)
		}
	}
}

func TestGoalReadAnswerRunAndSurfaces(t *testing.T) {
	e := newTestEngine(t)
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	if _, err := e.Settings.Update(func(s *config.Settings) {
		s.Provider = config.ProviderOpenRouter
	}); err != nil {
		t.Fatal(err)
	}

	note, err := e.Notebook.Save(notebook.Note{
		Metadata: notebook.Metadata{Title: "Move Checklist", Access: "general", Project: "Move"},
		Body:     "- [ ] Book truck\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.Goals.Create(goals.Goal{
		Title:     "Bike watch",
		Objective: "Track commuter bike under $500",
		Tools:     []string{goals.ToolWeb},
		CreatedBy: "assistant",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Goals.AppendNotes(g.ID, "2026-12-17", "Checked two shops."); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Goals.Update(g.ID, func(cur *goals.Goal) error {
		cur.Status = goals.StatusNeedsUser
		cur.Question = "Do you want step-through frames included?"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	priv, err := e.Goals.Create(goals.Goal{
		Title:     "Local secret goal",
		Objective: "Stay private",
		Profile:   "local",
		Tools:     []string{goals.ToolMemory},
		CreatedBy: "user",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Auto-approve tool confirmations in this test.
	e.Approvals = approvals.NewBroker(func(item approvals.Item) {
		if item.Status == approvals.StatusPending {
			_, _ = e.Approvals.Resolve(item.ID, true)
		}
	})

	ts := e.buildChatToolset(MainSession, e.Settings.Get()).Dispatch()
	detail, err := ts["goal_read"](t.Context(), json.RawMessage(`{"id":"`+g.ID+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail, "step-through") || !strings.Contains(detail, "Checked two shops.") {
		t.Fatalf("unexpected goal_read detail: %s", detail)
	}
	if _, err := ts["goal_read"](t.Context(), json.RawMessage(`{"id":"`+priv.ID+`"}`)); err == nil {
		t.Fatal("goal_read allowed access to private local goal")
	}
	if _, err := ts["goal_run"](t.Context(), json.RawMessage(`{"id":"`+priv.ID+`"}`)); err == nil {
		t.Fatal("goal_run allowed triggering private local goal")
	}

	// Answer the open question via goal_answer; use a no-op provider for the resumed run.
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{
		{Content: []luft.ContentBlock{{Type: luft.TypeToolUse, ID: "r1", Name: "goal_report", Input: json.RawMessage(`{"outcome":"nothing_new","summary":"Noted."}`)}}, StopReason: "tool_use"},
		{Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "Done."}}, StopReason: "end_turn"},
	}})
	ansOut, err := ts["goal_answer"](t.Context(), json.RawMessage(`{"id":"`+g.ID+`","answer":"Yes, include step-through frames."}`))
	if err != nil || !strings.Contains(ansOut, g.ID) {
		t.Fatalf("goal_answer failed: %q %v", ansOut, err)
	}
	e.Runner.Wait()
	notes, err := e.Goals.Notes(g.ID)
	if err != nil || !strings.Contains(notes, "Yes, include step-through frames.") {
		t.Fatalf("answer not persisted in goal notes: %q %v", notes, err)
	}

	// Full chat turn calling notebook_read, goal_read and briefing_read should
	// populate live Targets via Session.State while keeping History redacted.
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{
		{
			Content: []luft.ContentBlock{
				{Type: luft.TypeToolUse, ID: "n1", Name: "notebook_read", Input: json.RawMessage(`{"id":"` + note.ID + `"}`)},
				{Type: luft.TypeToolUse, ID: "g1", Name: "goal_read", Input: json.RawMessage(`{"id":"` + g.ID + `"}`)},
				{Type: luft.TypeToolUse, ID: "b1", Name: "briefing_read", Input: json.RawMessage(`{}`)},
			},
			StopReason: "tool_use",
		},
		{Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "Here are your checklist, goal and Today briefing."}}, StopReason: "end_turn"},
	}})
	if _, err := e.SendMessage(t.Context(), MainSession, "show my checklist and today"); err != nil {
		t.Fatal(err)
	}

	msgs, _, _, _ := e.Messages(t.Context(), MainSession)
	targets := map[string]string{}
	for _, m := range msgs {
		if m.Role == "activity" {
			targets[m.ToolName] = m.Target
		}
	}
	if targets["notebook_read"] != note.ID || targets["goal_read"] != g.ID {
		t.Fatalf("expected live surface targets, got %+v", targets)
	}

	// Verify stored History remained redacted (no raw note ID or body persisted).
	sess, err := luft.Load(context.Background(), e.Sessions, MainSession)
	if err != nil {
		t.Fatal(err)
	}
	histJSON, _ := json.Marshal(sess.History)
	if strings.Contains(string(histJSON), note.ID) || strings.Contains(string(histJSON), "Book truck") {
		t.Fatalf("stored chat history leaked notebook_read input/body: %s", string(histJSON))
	}

	// Revoking the note immediately drops its surface target on next Messages().
	note.Access = "private"
	if _, err := e.Notebook.Save(note); err != nil {
		t.Fatal(err)
	}
	msgs2, _, _, _ := e.Messages(t.Context(), MainSession)
	for _, m := range msgs2 {
		if m.ToolName == "notebook_read" && m.Target != "" {
			t.Fatalf("revoked note kept surface target: %+v", m)
		}
	}
}
