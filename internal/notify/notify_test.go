package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/config"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUnsupportedTopicsNeverSend(t *testing.T) {
	cfg := config.NotifySettings{NtfyToken: "saved", IncludeDetails: true}
	svc := New(func() config.NotifySettings { return cfg })
	svc.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("blocked topic reached the HTTP transport")
		return nil, nil
	})
	for _, raw := range []string{
		"", "topic", "https://", "https://push.example.org/", "https://ntfy.sh/topic",
		" http://NTFY.SH.:8080/topic ", "https://sub.ntfy.sh/topic",
		"https://private.example@ntfy.sh/topic", "https://ntfy。sh/topic",
	} {
		cfg.NtfyURL = raw
		for _, urgent := range []bool{false, true} {
			if sent, err := svc.Send(t.Context(), Message{Title: "goal", Urgent: urgent}); sent || err != nil {
				t.Errorf("Send(%q) = %v, %v", raw, sent, err)
			}
		}
		if err := svc.Test(t.Context()); err != ErrNotConfigured {
			t.Errorf("Test(%q) = %v", raw, err)
		}
	}
}

func TestNoPublicRedirectOrFallback(t *testing.T) {
	svc := New(func() config.NotifySettings {
		return config.NotifySettings{NtfyURL: "https://push.example.org/base/topic", NtfyToken: "saved"}
	})
	requests := 0
	svc.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.String() != "https://push.example.org/base" {
			t.Fatalf("unexpected destination %s", r.URL)
		}
		return &http.Response{
			StatusCode: http.StatusTemporaryRedirect,
			Header:     http.Header{"Location": {"https://ntfy.sh/"}},
			Body:       http.NoBody,
		}, nil
	})
	if _, err := svc.Send(t.Context(), Message{Title: "goal"}); err == nil {
		t.Fatal("accepted redirect while sending")
	}
	if err := svc.Test(t.Context()); err == nil || requests != 2 {
		t.Fatalf("test error %v, got %d requests", err, requests)
	}
}

func TestInQuietHours(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.UTC) }
	cases := []struct {
		start, end string
		now        time.Time
		want       bool
	}{
		{"22:00", "07:00", at(23, 0), true},
		{"22:00", "07:00", at(6, 59), true},
		{"22:00", "07:00", at(7, 0), false},
		{"22:00", "07:00", at(12, 0), false},
		{"09:00", "17:00", at(12, 0), true},
		{"", "", at(3, 0), false},
		{"bad", "07:00", at(3, 0), false},
	}
	for _, c := range cases {
		if got := InQuietHours(c.start, c.end, c.now); got != c.want {
			t.Errorf("InQuietHours(%s,%s,%s)=%v want %v", c.start, c.end, c.now.Format("15:04"), got, c.want)
		}
	}
}

func TestSendNtfy(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
	}))
	defer srv.Close()

	cfg := config.NotifySettings{NtfyURL: srv.URL + "/my-topic", NtfyToken: "tk", IncludeDetails: true, QuietStart: "00:00", QuietEnd: "23:59"}
	svc := New(func() config.NotifySettings { return cfg })
	svc.now = func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local) }

	// Non-urgent during quiet hours is suppressed.
	sent, err := svc.Send(context.Background(), Message{Title: "t", Body: "b"})
	if err != nil || sent {
		t.Fatalf("expected suppression in quiet hours, sent=%v err=%v", sent, err)
	}

	// Urgent goes through with details and auth.
	sent, err = svc.Send(context.Background(), Message{Title: "Needs you", Body: "Which dates?", Urgent: true})
	if err != nil || !sent {
		t.Fatalf("urgent send failed: sent=%v err=%v", sent, err)
	}
	if got["topic"] != "my-topic" || got["title"] != "Needs you" || got["message"] != "Which dates?" || got["priority"].(float64) != 4 {
		t.Fatalf("unexpected payload %+v", got)
	}
	if auth != "Bearer tk" {
		t.Fatalf("missing auth header, got %q", auth)
	}

	// Titles-only mode drops the body; AppURL + Path adds a deep-link click URL.
	cfg.IncludeDetails = false
	cfg.AppURL = "https://breeze.tailnet.ts.net/"
	got = nil
	_, _ = svc.Send(context.Background(), Message{Title: "Done", Body: "secret details", Urgent: true, Path: "/?goal=g_abc"})
	if got["message"] != "Done" || got["title"] != nil {
		t.Fatalf("expected title-only payload, got %+v", got)
	}
	if got["click"] != "https://breeze.tailnet.ts.net/?goal=g_abc" {
		t.Fatalf("expected click deep link, got %+v", got["click"])
	}
	if err := svc.Test(t.Context()); err != nil || got["click"] != "https://breeze.tailnet.ts.net/?view=today" {
		t.Fatalf("test push deep link = %v, err = %v", got["click"], err)
	}

	// Disabled when no URL.
	cfg.NtfyURL = ""
	if sent, _ := svc.Send(context.Background(), Message{Title: "x", Urgent: true}); sent {
		t.Fatalf("expected no send without URL")
	}
	if err := svc.Test(context.Background()); err != ErrNotConfigured {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
}
