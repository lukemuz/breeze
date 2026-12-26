// Package notify sends push notifications to the devices where the user turned
// them on. It uses web push: the phone's browser maker relays each message,
// which is encrypted so that only the device can read it.
package notify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/localfile"
	"github.com/lukemuz/breeze/internal/netguard"
)

// Message is one notification.
type Message struct {
	Title string
	Body  string
	// Urgent notifications bypass quiet hours.
	Urgent bool
	// Path opens part of the app when tapped, such as "/?chat=main". A newer
	// message with the same path replaces the older one.
	Path string
	// Unread is the number shown on the app icon, if any.
	Unread int
}

var (
	ErrNoDevices = errors.New("turn on notifications on a device first")
	errDevice    = errors.New("this browser gave an unusable notification address")
)

// Subscription is what a browser returns when notifications are turned on.
type Subscription = webpush.Subscription

// Device is one browser that receives notifications.
type Device struct {
	Owner string    `json:"owner,omitempty"`
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Added time.Time `json:"added"`
}

type device struct {
	Device
	Subscription Subscription `json:"subscription"`
}

type record struct {
	PublicKey  string   `json:"public_key"`
	PrivateKey string   `json:"private_key"`
	Devices    []device `json:"devices"`
}

const maxDevices = 20

// Service applies the user's preferences and delivers messages. The settings
// function is read on every send so changes apply at once.
type Service struct {
	settings func() config.NotifySettings
	client   *http.Client
	now      func() time.Time
	loc      *time.Location
	path     string

	mu    sync.Mutex
	saved record
}

// New loads the devices saved in dataDir and creates signing keys on first use.
func New(dataDir string, settings func() config.NotifySettings) (*Service, error) {
	s := &Service{
		settings: settings,
		client: &http.Client{
			Timeout: 10 * time.Second,
			// A device's address comes from a browser. Never let it reach this
			// computer or the local network.
			Transport:     netguard.PublicOnlyTransport(),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now:  time.Now,
		loc:  time.Local,
		path: filepath.Join(dataDir, "push.json"),
	}
	err := localfile.Read(s.path, &s.saved)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read notification devices: %w", err)
	}
	if s.saved.PrivateKey == "" {
		if s.saved.PrivateKey, s.saved.PublicKey, err = webpush.GenerateVAPIDKeys(); err != nil {
			return nil, err
		}
		return s, localfile.Save(s.path, s.saved)
	}
	return s, nil
}

// PublicKey is what a browser needs to accept messages from this server.
func (s *Service) PublicKey() string { return s.saved.PublicKey }

func (s *Service) Devices() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Device{}
	for _, d := range s.saved.Devices {
		out = append(out, d.Device)
	}
	return out
}

// Add turns on notifications for a browser. Adding it again updates it.
func (s *Service) Add(sub Subscription, name string) (Device, error) {
	return s.AddFor(sub, name, "")
}

func (s *Service) RemoveOwner(owner string) error {
	return s.change(func(list []device) ([]device, error) {
		return slices.DeleteFunc(list, func(d device) bool { return d.Owner == owner }), nil
	})
}

func (s *Service) AddFor(sub Subscription, name, owner string) (Device, error) {
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" || !netguard.ValidWebURL(sub.Endpoint) || len(sub.Keys.P256dh) > 200 || len(sub.Keys.Auth) > 100 || sub.Keys.P256dh == "" || sub.Keys.Auth == "" {
		return Device{}, errDevice
	}
	name = truncate(strings.Join(strings.Fields(name), " "), 40)
	if name == "" {
		name = "Browser"
	}
	sum := sha256.Sum256([]byte(sub.Endpoint))
	d := device{Device{owner, hex.EncodeToString(sum[:8]), name, s.now().UTC()}, sub}
	return d.Device, s.change(func(list []device) ([]device, error) {
		if i := slices.IndexFunc(list, func(v device) bool { return v.ID == d.ID }); i >= 0 {
			if owner != "" && list[i].Owner != owner {
				return nil, errDevice
			}
			d.Added = list[i].Added
			list[i] = d
			return list, nil
		}
		if len(list) >= maxDevices {
			return nil, errors.New("too many devices, remove one first")
		}
		return append(list, d), nil
	})
}

// Remove turns off notifications for a device.
func (s *Service) Remove(id string) error {
	return s.change(func(list []device) ([]device, error) {
		return slices.DeleteFunc(list, func(d device) bool { return d.ID == id }), nil
	})
}

func (s *Service) change(edit func([]device) ([]device, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.saved
	var err error
	if next.Devices, err = edit(slices.Clone(next.Devices)); err != nil {
		return err
	}
	if err := localfile.Save(s.path, next); err != nil {
		return err
	}
	s.saved = next
	return nil
}

// Send delivers m to every device unless quiet hours apply. It reports
// whether any device was tried.
func (s *Service) Send(ctx context.Context, m Message) (bool, error) {
	cfg := s.settings()
	if !m.Urgent && InQuietHours(cfg.QuietStart, cfg.QuietEnd, s.now().In(s.loc)) {
		return false, nil
	}
	if !cfg.IncludeDetails {
		m.Title = "Breeze"
		m.Body = ""
	}
	return s.deliver(ctx, m)
}

// Test sends a test message, ignoring quiet hours.
func (s *Service) Test(ctx context.Context) error {
	sent, err := s.deliver(ctx, Message{Title: "Notifications work", Body: "Breeze will let you know here when something needs you.", Urgent: true, Path: "/"})
	if !sent {
		return ErrNoDevices
	}
	return err
}

func (s *Service) deliver(ctx context.Context, m Message) (bool, error) {
	s.mu.Lock()
	saved := s.saved
	saved.Devices = slices.Clone(saved.Devices)
	s.mu.Unlock()
	payload, err := json.Marshal(map[string]any{"title": truncate(m.Title, 120), "body": truncate(strings.ReplaceAll(m.Body, "**", ""), 500), "path": m.Path, "unread": m.Unread})
	if err != nil {
		return false, err
	}
	opts := webpush.Options{
		HTTPClient: s.client, TTL: 24 * 60 * 60, Urgency: webpush.UrgencyNormal,
		VAPIDPublicKey: saved.PublicKey, VAPIDPrivateKey: saved.PrivateKey,
		// Push services require a contact. This one identifies nobody.
		Subscriber: "breeze@example.com",
	}
	if m.Urgent {
		opts.Urgency = webpush.UrgencyHigh
	}
	errs := make([]error, len(saved.Devices))
	var wg sync.WaitGroup
	for i, d := range saved.Devices {
		wg.Go(func() { errs[i] = s.push(ctx, d, payload, opts) })
	}
	wg.Wait()
	return len(errs) > 0, errors.Join(errs...)
}

func (s *Service) push(ctx context.Context, d device, payload []byte, opts webpush.Options) error {
	// The library pads the slice it is given, so each device needs its own.
	resp, err := webpush.SendNotificationWithContext(ctx, slices.Clone(payload), &d.Subscription, &opts)
	if err != nil {
		return fmt.Errorf("could not notify %s: %w", d.Name, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		// The app was removed from the device, or notifications were turned off there.
		return errors.Join(fmt.Errorf("%s no longer accepts notifications, so it was removed", d.Name), s.Remove(d.ID))
	case resp.StatusCode >= 300:
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("could not notify %s: %s %s", d.Name, resp.Status, strings.TrimSpace(string(msg)))
	}
	return nil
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

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
