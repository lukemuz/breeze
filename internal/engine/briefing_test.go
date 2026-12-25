package engine

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

type scriptedProvider struct {
	mu    sync.Mutex
	turns []luft.ProviderResponse
	// systems are the instructions of each call.
	systems []string
}

func (p *scriptedProvider) Call(_ context.Context, req luft.ProviderRequest) (luft.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.systems = append(p.systems, req.System)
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

	if err := e.Chats.Create(t.Context(), chats.Chat{ID: "chat-bike", Title: "Bike watch", Options: chats.Options{Unread: true}}); err != nil {
		t.Fatal(err)
	}
	if err := e.appendToChat(t.Context(), "chat-bike", luft.Message{Role: luft.RoleAssistant, Content: say("Is $600 still your delivered cap?").Content}); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = e.Approvals.Request(t.Context(), MainSession, "tool", "Private tax review", nil) }()
	for len(e.Approvals.ListPending()) == 0 {
		time.Sleep(time.Millisecond)
	}

	ts := e.buildChatToolset(MainSession, e.Settings.Get()).Dispatch()
	if ts["briefing_read"] == nil {
		t.Fatal("briefing_read missing from MainSession")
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
	if strings.Contains(raw, "Secret medical bill") || strings.Contains(raw, "Private tax review") {
		t.Fatalf("leaked private items into briefing_read: %s", raw)
	}
	if got.HiddenCount < 2 || got.HiddenDecisions < 1 {
		t.Fatalf("expected hidden counts for the private task and approval, got %+v", got)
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

	req := luft.Message{Content: []luft.ContentBlock{{ID: "c1", Name: "briefing_read", Input: json.RawMessage(`{"include_reviewed":true}`)}}}
	redacted, saved := storedExchange(req, []luft.ToolResult{{ToolUseID: "c1", Content: "sensitive snapshot"}})
	if string(redacted.Content[0].Input) != "{}" || saved.Content[0].Content == "sensitive snapshot" {
		t.Fatal("briefing_read was not redacted in storedExchange")
	}
}
