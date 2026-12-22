package engine

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/lukemuz/luft"
)

// Minimal valid 1x1 transparent PNG.
var tinyPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
	0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49,
	0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
}

func TestAttachmentsValidationAndFlattening(t *testing.T) {
	e := newTestEngine(t)
	e.SetCustomProvider(builtInMockProvider{})
	ctx := t.Context()

	// Fake image bytes must be rejected.
	_, err := buildUserMessage(ctx, "look", []Attachment{{
		Name:      "fake.png",
		MediaType: "image/png",
		Data:      base64.StdEncoding.EncodeToString([]byte("not a png")),
	}})
	if err == nil {
		t.Fatal("accepted non-image bytes as PNG")
	}

	// Valid PNG + text file attachment.
	imgData := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	reply, err := e.SendChatRequest(ctx, ChatRequest{
		SessionID: MainSession,
		Text:      "Summarize these two attachments",
		Attachments: []Attachment{
			{Name: "receipt.png", MediaType: "image/png", Data: imgData},
			{Name: "notes.csv", MediaType: "text/csv", Data: "item,cost\nbike,450\n"},
		},
	})
	if err != nil || reply.Body == "" {
		t.Fatalf("SendChatRequest failed: %v %+v", err, reply)
	}

	msgs, _, _, _ := e.Messages(ctx, MainSession)
	if len(msgs) < 2 {
		t.Fatalf("expected user + assistant messages, got %+v", msgs)
	}
	userRow := msgs[0]
	if userRow.Body != "Summarize these two attachments" {
		t.Fatalf("raw attachment leaked into user bubble body: %q", userRow.Body)
	}
	if len(userRow.Attachments) != 2 {
		t.Fatalf("expected 2 flattened attachments, got %+v", userRow.Attachments)
	}
	if !strings.HasPrefix(userRow.Attachments[0].DataURL, "data:image/png;base64,") {
		t.Fatalf("missing image thumbnail data URL: %+v", userRow.Attachments[0])
	}
	if userRow.Attachments[1].Name != "notes.csv" || userRow.Attachments[1].DataURL != "" {
		t.Fatalf("unexpected file attachment chip: %+v", userRow.Attachments[1])
	}

	// Verify model history actually carries the image block + text block.
	sess, err := luft.Load(ctx, e.Sessions, MainSession)
	if err != nil {
		t.Fatal(err)
	}
	var sawImage, sawCSV bool
	for _, b := range sess.History[0].Content {
		if b.Type == luft.TypeImage && strings.HasPrefix(b.Source, "data:image/png;base64,") {
			sawImage = true
		}
		if b.Type == luft.TypeText && strings.Contains(b.Text, "bike,450") {
			sawCSV = true
		}
	}
	if !sawImage || !sawCSV {
		t.Fatalf("missing image (%v) or csv (%v) in stored model history", sawImage, sawCSV)
	}
}

func TestMultiThreadChatLifecycle(t *testing.T) {
	e := newTestEngine(t)
	e.SetCustomProvider(builtInMockProvider{})
	ctx := t.Context()

	th, err := e.CreateThread(ctx, "")
	if err != nil || !strings.HasPrefix(th.ID, "chat-") {
		t.Fatalf("CreateThread failed: %+v %v", th, err)
	}
	// Extra chat-* threads get full Main Chat tools (briefing_read, notebook_read).
	ts := e.buildChatToolset(th.ID, e.Settings.Get()).Dispatch()
	if ts["briefing_read"] == nil || ts["notebook_read"] == nil || ts["notebook_propose"] == nil {
		t.Fatal("chat-* thread missing general chat tools")
	}

	if _, err := e.SendMessage(ctx, th.ID, "Plan our Colorado move"); err != nil {
		t.Fatal(err)
	}
	threads := e.Threads(ctx)
	var found *Thread
	for i := range threads {
		if threads[i].ID == th.ID {
			found = &threads[i]
		}
	}
	if found == nil || !strings.Contains(found.Title, "Colorado move") {
		t.Fatalf("expected auto-titled thread in list, got %+v", threads)
	}

	// Deleting main must fail; deleting chat-* archives it to Main Chat History and removes it.
	if err := e.DeleteThread(ctx, MainSession); err == nil {
		t.Fatal("allowed deleting main session")
	}
	if err := e.DeleteThread(ctx, th.ID); err != nil {
		t.Fatal(err)
	}
	for _, cur := range e.Threads(ctx) {
		if cur.ID == th.ID {
			t.Fatal("deleted thread still listed")
		}
	}
	archives, err := e.Archives(ctx, MainSession, "Colorado")
	if err != nil || len(archives) != 1 {
		t.Fatalf("expected deleted thread to be archived in Main Chat history, got %+v %v", archives, err)
	}
}
