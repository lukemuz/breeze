package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/server"
)

type weekendSite string

func (site weekendSite) RoundTrip(req *http.Request) (*http.Response, error) {
	status := 200
	if req.URL.Path == "/broken" {
		status = 503
	}
	return &http.Response{StatusCode: status, Request: req, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader(string(site)))}, nil
}
func TestMondayBriefing(t *testing.T) {
	dir := t.TempDir()
	var e *engine.Engine
	var srv *server.Server
	restart := func() {
		var err error
		e, err = engine.New(dir, t.TempDir())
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
	_, err = e.Goals.Create(goals.Goal{Title: "Review", Objective: "Await approval", Status: goals.StatusWaiting, Action: &goals.Action{ID: "proposal", State: "pending", Kind: "add_task"}})
	if err != nil {
		t.Fatal(err)
	}
	old := now.Add(-72 * time.Hour)
	ids := []string{}
	for _, path := range []string{"changed", "broken"} {
		g, err := e.Goals.Create(goals.Goal{Title: path, Objective: "Watch", Status: goals.StatusActive, Profile: "watch", Source: "https://example.org/" + path, Tools: []string{"web"}, LastDigest: "old", LastVerified: &old, NextRunAt: old.Add(6 * time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, g.ID)
	}
	restart()
	e.WebTransport = weekendSite("new availability")
	e.Runner.DispatchDue(t.Context())
	e.Runner.Wait()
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
	for kind, count := range map[string]int{"task": 1, "decision": 1, "failure": 1, "gap": 2, "update": 1, "warning": 0} {
		if len(items[kind]) != count {
			t.Fatalf("want %d %s, got %+v", count, kind, items)
		}
	}
	gap := items["gap"][0]
	if gap.Verified == nil || !gap.Verified.Equal(old) || gap.Scheduled == nil || !gap.Scheduled.Equal(old.Add(6*time.Hour)) {
		t.Fatal(gap)
	}
	var rec goals.RunRecord
	call("/api/goals/"+gap.Goal+"/runs/"+gap.Run, "", 200, &rec)
	if rec.ID != gap.Run {
		t.Fatal(rec)
	}
	call("/api/briefing/"+items["task"][0].ID, `{"action":"hour"}`, 200, nil)
	call("/api/briefing/"+items["decision"][0].ID, `{"action":"review"}`, 409, nil)
	call("/api/briefing/"+items["update"][0].ID, `{"action":"review"}`, 200, nil)
	restart()
	items = read()
	if len(items["update"]) != 1 || items["task"][0].Review != "snoozed" || items["update"][0].Review != "reviewed" {
		t.Fatal(items)
	}
	e.WebTransport = weekendSite("a second change")
	if err = e.Runner.RunNow(ids[0], "manual"); err != nil {
		t.Fatal(err)
	}
	e.Runner.Wait()
	items = read()
	if len(items["update"]) != 2 || items["update"][0].Review != "" {
		t.Fatal(items)
	}
	if err = os.WriteFile(filepath.Join(e.Goals.Dir(), ids[0], "runs.jsonl"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	restart()
	if len(read()["warning"]) == 0 {
		t.Fatal("silent history damage")
	}
}
