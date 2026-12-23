package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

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
	if paired := call(200, "POST", "/api/pair", "", map[string]string{"code": got.Code}); paired.Token != testToken {
		t.Fatal(paired)
	}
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
