// Package notify sends push notifications for things that need the user:
// approval requests, goal questions, finished or failed goals.
//
// The first backend is ntfy (https://ntfy.sh or self-hosted). Notifications
// are opt-in: nothing is sent until the user configures a topic URL.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/config"
)

// Message is one notification.
type Message struct {
	Title string
	Body  string
	// Urgent notifications bypass quiet hours and use high priority.
	Urgent bool
	Tags   []string
}

// ErrNotConfigured is returned by Test when no topic URL is set.
var ErrNotConfigured = errors.New("notifications are not configured (set an ntfy topic URL)")

// Service applies user preferences (quiet hours, detail level) and delivers
// messages. The settings function is read on every send so changes apply live.
type Service struct {
	settings func() config.NotifySettings
	client   *http.Client
	now      func() time.Time
	loc      *time.Location
}

// New creates a Service.
func New(settings func() config.NotifySettings) *Service {
	return &Service{
		settings: settings,
		client:   &http.Client{Timeout: 10 * time.Second},
		now:      time.Now,
		loc:      time.Local,
	}
}

// Send delivers m unless notifications are off or quiet hours apply.
// It returns (sent, error).
func (s *Service) Send(ctx context.Context, m Message) (bool, error) {
	cfg := s.settings()
	if strings.TrimSpace(cfg.NtfyURL) == "" {
		return false, nil
	}
	if !m.Urgent && InQuietHours(cfg.QuietStart, cfg.QuietEnd, s.now().In(s.loc)) {
		return false, nil
	}
	if !cfg.IncludeDetails {
		m.Body = ""
	}
	return true, publishNtfy(ctx, s.client, cfg.NtfyURL, cfg.NtfyToken, m)
}

// Test sends a test message, ignoring quiet hours.
func (s *Service) Test(ctx context.Context) error {
	cfg := s.settings()
	if strings.TrimSpace(cfg.NtfyURL) == "" {
		return ErrNotConfigured
	}
	return publishNtfy(ctx, s.client, cfg.NtfyURL, cfg.NtfyToken, Message{
		Title: "Breeze notifications work",
		Body:  "You'll get a push when a goal needs you, finishes, or something needs approval.",
		Tags:  []string{"wind_face"},
	})
}

// InQuietHours reports whether now falls inside [start, end), which may span
// midnight. Empty or invalid bounds disable quiet hours.
func InQuietHours(start, end string, now time.Time) bool {
	st, err1 := time.Parse("15:04", strings.TrimSpace(start))
	en, err2 := time.Parse("15:04", strings.TrimSpace(end))
	if err1 != nil || err2 != nil {
		return false
	}
	cur := now.Hour()*60 + now.Minute()
	a := st.Hour()*60 + st.Minute()
	b := en.Hour()*60 + en.Minute()
	switch {
	case a == b:
		return false
	case a < b:
		return cur >= a && cur < b
	default:
		return cur >= a || cur < b
	}
}

// publishNtfy uses ntfy's JSON publishing API so titles and bodies can carry
// any UTF-8. topicURL is e.g. https://ntfy.sh/my-topic.
func publishNtfy(ctx context.Context, client *http.Client, topicURL, token string, m Message) error {
	u, err := url.Parse(strings.TrimSpace(topicURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("invalid ntfy URL %q", topicURL)
	}
	topic := path.Base(u.Path)
	if topic == "" || topic == "/" || topic == "." {
		return fmt.Errorf("ntfy URL must include a topic, e.g. https://ntfy.sh/my-topic")
	}
	u.Path = path.Dir(u.Path)
	if u.Path == "." {
		u.Path = "/"
	}
	u.RawQuery = ""

	payload := map[string]any{"topic": topic, "priority": 3}
	if m.Urgent {
		payload["priority"] = 4
	}
	if strings.TrimSpace(m.Body) != "" {
		payload["title"] = m.Title
		payload["message"] = truncate(m.Body, 3000)
	} else {
		payload["message"] = m.Title
	}
	if len(m.Tags) > 0 {
		payload["tags"] = m.Tags
	}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("ntfy returned %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
