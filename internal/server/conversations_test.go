package server_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lukemuz/breeze/internal/engine"
)

func TestConversationSearchAPI(t *testing.T) {
	e := newEnv(t)
	const path = "/api/chat/search"
	q := map[string]string{"query": `"TEST phrase" needle`}
	if r := e.do(t, "POST", path, q, "Authorization", ""); r.StatusCode != 401 {
		t.Fatalf("unauthenticated search: %d", r.StatusCode)
	}
	if r := e.do(t, "POST", path, map[string]string{"query": " "}); r.StatusCode != 400 {
		t.Fatalf("empty search: %d", r.StatusCode)
	}
	const message = "test phrase with a needle"
	if r := e.do(t, "POST", "/api/chat", map[string]any{"message": message, "sync": true}); r.StatusCode != 200 {
		t.Fatalf("send message: %d", r.StatusCode)
	}
	var page engine.ConversationPage
	r := e.do(t, "POST", path, q)
	if err := json.NewDecoder(r.Body).Decode(&page); err != nil || len(page.Hits) == 0 || r.Header.Get("Cache-Control") != "no-store" {
		t.Fatal(err, page, r.StatusCode)
	}
	ref, ok := strings.CutPrefix(page.Hits[0].Link, "#conversation=")
	if !ok {
		t.Fatal(page.Hits[0].Link)
	}
	if r := e.do(t, "POST", "/api/chat/clear", map[string]string{"session_id": "main"}); r.StatusCode != 200 {
		t.Fatalf("archive: %d", r.StatusCode)
	}
	var view engine.ConversationView
	r = e.do(t, "GET", "/api/chat/conversations/"+ref, nil)
	if err := json.NewDecoder(r.Body).Decode(&view); err != nil || view.Match == "" || view.Thread != "" || len(view.Messages) == 0 || view.Messages[0].Body != message {
		t.Fatal(err, view, r.StatusCode)
	}
}
