package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/breeze/internal/server"
)

func TestSignInAPhone(t *testing.T) {
	e := newEnv(t)
	serve := `{}`
	srv, err := server.New(e.eng, server.Options{Token: testToken, Addr: "127.0.0.1:8787", Tailscale: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "serve" {
			return []byte(serve), nil
		}
		return []byte(`{"BackendState":"Running","Self":{"DNSName":"desk.tail1.ts.net."}}`), nil
	}, StaticFS: fstest.MapFS{"index.html": {Data: []byte("page")}, "assets/a.js": {Data: []byte("x")}}})
	if err != nil {
		t.Fatal(err)
	}
	e.ts.Config.Handler = srv
	call := func(want int, method, path, auth string, body any) (out struct {
		Setup, Address, Code, Link, QR, Token, ID string
		SignedIn                                  bool `json:"signed_in"`
		Devices                                   []struct{ ID, Name string }
	}) {
		t.Helper()
		r := e.do(t, method, path, body, "Authorization", auth)
		if r.StatusCode != want {
			t.Fatalf("%s %s = %d, want %d", method, path, r.StatusCode, want)
		}
		_ = json.NewDecoder(r.Body).Decode(&out)
		return out
	}
	mine := "Bearer " + testToken
	call(401, "POST", "/api/phone/code", "", nil)
	if got := call(200, "GET", "/api/phone", mine, nil); got.Setup != "serve" {
		t.Fatal(got)
	}
	call(409, "POST", "/api/phone/code", mine, nil)
	serve = `{"Web":{"desk.tail1.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8787"}}}}}`
	got := call(200, "POST", "/api/phone/code", mine, nil)
	if got.Link != "https://desk.tail1.ts.net/#phone="+got.Code || !strings.HasPrefix(got.QR, "<svg") || strings.Contains(got.QR, testToken) {
		t.Fatal(got)
	}
	call(403, "POST", "/api/pair", "", map[string]string{"code": "AAAA-AAAA"})
	paired := call(200, "POST", "/api/pair", "", map[string]string{"code": got.Code})
	if paired.Token == "" || paired.Token == testToken {
		t.Fatal(paired)
	}
	auth := "Bearer " + paired.Token
	call(200, "GET", "/api/state", auth, nil)
	for _, p := range []string{"/api/phone/code", "/api/settings", "/api/mcp/test", "/api/chatgpt"} {
		call(403, "POST", p, auth, nil)
	}
	// A phone has the same say as the computer in when a chat asks.
	call(200, "POST", "/api/chat/access", auth, map[string]any{"auto": true})
	call(200, "POST", "/api/chat/access", auth, map[string]any{"auto": false})
	// It can also end a chat's work in a folder.
	call(200, "POST", "/api/chat/leave", auth, map[string]any{"session_id": "main"})
	// Pins are shared, so a phone can change them.
	for _, c := range []struct {
		pinned bool
		want   int
	}{{true, 1}, {true, 1}, {false, 0}} {
		call(200, "POST", "/api/folder/pin", auth, map[string]any{"item": "file:shop/a.md", "pinned": c.pinned})
		if n := len(e.state(t).Pins); n != c.want {
			t.Fatalf("%d pins, want %d", n, c.want)
		}
	}
	call(400, "POST", "/api/folder/pin", auth, map[string]any{"item": "/etc/passwd", "pinned": true})
	call(403, "POST", "/api/projects", auth, map[string]any{"name": "x", "root": "/"})
	call(200, "DELETE", "/api/phone/devices/self", auth, nil)
	call(401, "GET", "/api/state", auth, nil)
	call(403, "POST", "/api/pair", "", map[string]string{"code": got.Code})
	if !call(200, "GET", "/api/phone", mine, nil).SignedIn {
		t.Fatal("not signed in")
	}

	// An address set in Settings replaces Tailscale's.
	for _, bad := range []string{"http://a.example", "https://a.example/x", "ftp://a", "https://"} {
		call(400, "POST", "/api/settings", mine, map[string]any{"notify": map[string]string{"app_url": bad}})
	}
	call(200, "POST", "/api/settings", mine, map[string]any{"notify": map[string]string{"app_url": "https://breeze.example/"}})
	if got := call(200, "GET", "/api/phone", mine, nil); got.Address != "https://breeze.example" {
		t.Fatal(got)
	}

	call(400, "POST", "/api/notify/test", mine, nil)
	call(400, "POST", "/api/push", mine, map[string]any{"subscription": map[string]string{"endpoint": "http://127.0.0.1/"}})
	d := call(200, "POST", "/api/push", mine, map[string]any{"name": "iPhone", "subscription": map[string]any{"endpoint": "https://push.example/a", "keys": map[string]string{"p256dh": "a", "auth": "b"}}})
	if got := call(200, "GET", "/api/phone", mine, nil); len(got.Devices) != 1 || got.Devices[0].ID != d.ID || got.Devices[0].Name != "iPhone" {
		t.Fatal(got)
	}
	call(200, "DELETE", "/api/push/"+d.ID, mine, nil)
	if got := call(200, "GET", "/api/phone", mine, nil); len(got.Devices) != 0 {
		t.Fatal(got)
	}

	// An installed app must not get stuck on an old version.
	for path, want := range map[string]string{"/": "no-cache", "/assets/a.js": "immutable", "/assets/old.js": "no-cache"} {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), want) {
			t.Error(path, w.Code, w.Header())
		}
	}
}

func TestPhonePersistsAcrossRestart(t *testing.T) {
	e := newEnv(t)
	if r := e.do(t, "POST", "/api/settings", map[string]any{"notify": map[string]string{"app_url": "https://phone.example"}}); r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	var auth struct{ Code, Token string }
	decode := func(r *http.Response) {
		if r.StatusCode/100 != 2 {
			t.Fatal(r.StatusCode)
		}
		if err := json.NewDecoder(r.Body).Decode(&auth); err != nil {
			t.Fatal(err)
		}
	}
	decode(e.do(t, "POST", "/api/phone/code", nil))
	decode(e.do(t, "POST", "/api/pair", map[string]string{"code": auth.Code, "name": "My phone"}))
	if auth.Token == testToken || auth.Token == "" {
		t.Fatal("shared token")
	}
	restart := func() {
		s, err := server.New(e.eng, server.Options{Token: testToken})
		if err != nil {
			t.Fatal(err)
		}
		e.ts.Config.Handler = s
	}
	restart()
	call := func(method, path string, body any, want int) {
		if r := e.do(t, method, path, body, "Authorization", "Bearer "+auth.Token); r.StatusCode != want {
			t.Fatal(path, r.StatusCode)
		}
	}
	call("GET", "/api/state", nil, 200)
	call("POST", "/api/projects", map[string]string{"name": "Home", "title": "Home", "root": e.workspace}, 403)
	call("POST", "/api/desktop-view", map[string]string{"session": "main"}, 403)
	// A phone can give the permission to work without asking, and take it away.
	if _, err := e.eng.SaveFolder(projects.Project{Name: "code", Title: "code", Root: e.workspace}, true); err != nil {
		t.Fatal(err)
	}
	for path, name := range map[string]string{"/api/projects/access": "folder", "/api/chat/access": "session_id"} {
		target := map[string]string{"folder": "code", "session_id": "main"}[name]
		call("POST", path, map[string]any{name: target, "auto": true}, 200)
		call("POST", path, map[string]any{name: target, "auto": false}, 200)
	}
	call("POST", "/api/approvals/any", map[string]any{"approved": true, "auto": true}, 404)
	call("POST", "/api/directories", map[string]string{}, 403)
	var phone struct{ Sessions []struct{ ID, Name string } }
	if err := json.NewDecoder(e.do(t, "GET", "/api/phone", nil).Body).Decode(&phone); err != nil || len(phone.Sessions) != 1 || phone.Sessions[0].Name != "My phone" {
		t.Fatal("missing device", err)
	}
	if code := e.do(t, "DELETE", "/api/phone/devices/"+phone.Sessions[0].ID, nil).StatusCode; code != 200 {
		t.Fatal(code)
	}
	restart()
	call("GET", "/api/state", nil, 401)
	call("GET", "/api/events", nil, 401)
}
