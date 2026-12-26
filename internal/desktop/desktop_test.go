package desktop

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestActivation(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewUnstartedServer(nil)
	defer server.Close()
	h, err := New(dir, server.Listener.Addr().String(), func() {})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = http.HandlerFunc(h.Activate)
	server.Start()
	ticket, err := Reopen(dir, h.Address)
	if err != nil || !h.Redeem(ticket) || h.Redeem(ticket) {
		t.Fatalf("expected one use, err=%v", err)
	}
	h.tickets["old"] = time.Now().Add(-time.Second)
	if h.Redeem("old") || h.Redeem("") {
		t.Fatal("accepted expired or missing ticket")
	}
	if _, err := Reopen(t.TempDir(), h.Address); err == nil {
		t.Fatal("crossed data directories")
	}
	for _, bad := range []func(*http.Request){
		func(r *http.Request) { r.Host = "wrong.example" },
		func(r *http.Request) { r.RemoteAddr = "192.0.2.1:1234" },
		func(r *http.Request) { r.Header.Set("Origin", "https://example.org") },
		func(r *http.Request) { r.Header.Set("X-Forwarded-For", "192.0.2.1") },
		func(r *http.Request) { r.Header.Del("Breeze-Launcher") },
	} {
		r := httptest.NewRequest("POST", server.URL+"/api/desktop/open", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Breeze-Launcher", h.Key)
		bad(r)
		w := httptest.NewRecorder()
		h.Activate(w, r)
		if w.Code != 403 {
			t.Fatalf("expected rejection, got %d", w.Code)
		}
	}
}
