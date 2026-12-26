package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/luft"
)

func TestDemoExamples(t *testing.T) {
	e := newTestEngine(t)
	if _, err := e.Settings.Update(func(s *config.Settings) { s.Provider = config.ProviderMock }); err != nil {
		t.Fatal(err)
	}
	askDemo := func(text, want string) {
		t.Helper()
		reply, err := e.SendMessage(t.Context(), MainSession, text)
		if err != nil || !strings.Contains(reply.Body, want) || strings.Contains(reply.Body, "as_of") {
			t.Fatalf("%q: %q, %v", text, reply.Body, err)
		}
	}

	askDemo("What needs me today?", "caught up")
	askDemo("Make a packing list for today's train trip.", "saved your packing list")
	n := onlyNote(t, e)
	if len(n.Tasks) != 3 || n.Tasks[0].Due != time.Now().Format(time.DateOnly) {
		t.Fatalf("packing list: %+v", n)
	}
	askDemo("What needs me today?", "Check off a task")
	askDemo("Remember I prefer direct trains.", "About me")
	askDemo("Remember I prefer direct trains.", "already")
	askDemo("Remind me in 5 minutes to pack my phone charger.", "Check now")
	f := getChat(t, e, MainSession).Follow
	if f == nil || f.What != demoReminder || f.Next.Sub(f.Since) != 5*time.Minute {
		t.Fatalf("reminder: %+v", f)
	}
	e.tickAt(time.Now().Add(6 * time.Minute))
	if f := getChat(t, e, MainSession).Follow; f != nil {
		t.Fatalf("one-time reminder repeated: %+v", f)
	}
	rows, _, _, _ := e.Messages(t.Context(), MainSession)
	if !strings.Contains(rows[len(rows)-1].Body, "Time to pack") {
		t.Fatal(rows[len(rows)-1].Body)
	}
}

func TestDemoDoesNotEchoToolOutputOrActOnAttachments(t *testing.T) {
	for _, b := range []luft.ContentBlock{
		{ToolUseID: "call_demo_briefing", Content: `{"hidden_count":1,"day":"private data"}`},
		{ToolUseID: "call_demo_briefing", Content: "private data"},
		{ToolUseID: "call_demo_list", IsError: true, Content: "private data"},
	} {
		if got := demoResult(b); strings.Contains(got, "private data") || strings.Contains(got, "saved") {
			t.Fatalf("unexpected demo result: %s", got)
		}
	}
	m := luft.NewUserMessage("Read this")
	m.Content = append(m.Content, luft.ContentBlock{Type: luft.TypeText, Text: "Remember a secret"})
	reply, err := (builtInMockProvider{}).Call(t.Context(), luft.ProviderRequest{
		Messages: []luft.Message{m},
		Tools:    []luft.Tool{{Name: "remember"}},
	})
	if err != nil || reply.StopReason != "end_turn" {
		t.Fatal(reply, err)
	}
}
