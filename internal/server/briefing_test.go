package server_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/server"
)

func TestMondayBriefing(t *testing.T) {
	dir := t.TempDir()
	var e *engine.Engine
	var srv *server.Server
	restart := func() {
		var err error
		e, err = engine.New(dir)
		if err != nil {
			t.Fatal(err)
		}
		srv, err = server.New(e, server.Options{Token: testToken})
		if err != nil {
			t.Fatal(err)
		}
	}
	restart()
	call := func(path, body string, status int, dest any) {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s", path, w.Body.String())
		}
		if dest != nil {
			if err := json.Unmarshal(w.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	now := time.Now()
	_, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Private", Access: "private"}, Body: "- [ ] personal deadline @" + now.AddDate(0, 0, -1).Format("2006-01-02")})
	if err != nil {
		t.Fatal(err)
	}
	for id, c := range map[string]chats.Options{
		"chat-news":    {Unread: true, Follow: &chats.Follow{What: "Watch", Next: now.Add(time.Hour), Log: []chats.Check{{At: now, Note: "Price dropped", Told: true}}}},
		"chat-unread":  {Unread: true},
		"chat-trouble": {Follow: &chats.Follow{What: "Watch", Log: []chats.Check{{At: now, Trouble: "The site is down"}}}},
		"chat-quiet":   {Follow: &chats.Follow{What: "Watch", Log: []chats.Check{{At: now, Trouble: "down"}, {At: now, Note: "same"}}}},
	} {
		if err := e.Chats.Create(t.Context(), chats.Chat{ID: id, Title: id, Options: c}); err != nil {
			t.Fatal(err)
		}
	}
	go func() { _, _ = e.Approvals.Request(t.Context(), "chat-news", "tool", "Save a draft", nil) }()
	for len(e.Approvals.ListPending()) == 0 {
		time.Sleep(time.Millisecond)
	}
	read := func() map[string][]briefing.Item {
		var report briefing.Report
		call("/api/briefing", "", 200, &report)
		out := map[string][]briefing.Item{}
		for _, it := range report.Items {
			out[it.Kind] = append(out[it.Kind], it)
		}
		return out
	}
	items := read()
	for kind, count := range map[string]int{"task": 1, "decision": 1, "failure": 1, "update": 2, "warning": 0} {
		if len(items[kind]) != count {
			t.Fatalf("want %d %s, got %+v", count, kind, items)
		}
	}
	if items["failure"][0].Chat != "chat-trouble" || items["decision"][0].Chat != "chat-news" {
		t.Fatal(items)
	}
	call("/api/briefing/"+items["task"][0].ID, `{"action":"hour"}`, 200, nil)
	call("/api/briefing/"+items["decision"][0].ID, `{"action":"review"}`, 409, nil)
	for _, u := range items["update"] {
		call("/api/briefing/"+u.ID, `{"action":"review"}`, 200, nil)
	}
	restart()
	items = read()
	if len(items["update"]) != 1 || items["update"][0].Chat != "chat-news" || items["task"][0].Review != "snoozed" || items["update"][0].Review != "reviewed" {
		t.Fatal(items)
	}
	for _, id := range []string{"chat-news", "chat-unread"} {
		if c, err := e.Chats.Get(t.Context(), id); err != nil || c.Unread {
			t.Fatalf("review should clear unread on %s: err=%v unread=%v", id, err, c.Unread)
		}
	}
	var res struct {
		Settings struct {
			AIBriefing       bool   `json:"ai_briefing"`
			BriefingProvider string `json:"briefing_provider"`
		} `json:"settings"`
	}
	call("/api/settings", `{"briefing_provider":"claude"}`, 400, nil)
	call("/api/settings", `{"briefing_provider":"local"}`, 200, &res)
	if !res.Settings.AIBriefing || res.Settings.BriefingProvider != "local" {
		t.Fatalf("unexpected briefing settings: %+v", res.Settings)
	}
	call("/api/settings", `{"briefing_provider":""}`, 200, &res)
	if res.Settings.AIBriefing || res.Settings.BriefingProvider != "" {
		t.Fatalf("expected briefing cleared: %+v", res.Settings)
	}
}
