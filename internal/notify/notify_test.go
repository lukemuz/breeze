package notify

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/netguard"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

var b64 = base64.RawURLEncoding

// phone stands in for a browser that turned on notifications.
type phone struct {
	key  *ecdh.PrivateKey
	auth []byte
	sub  Subscription
}

func newPhone(t *testing.T, endpoint string) phone {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := phone{key: key, auth: make([]byte, 16), sub: Subscription{Endpoint: endpoint}}
	_, _ = rand.Read(p.auth)
	p.sub.Keys.P256dh, p.sub.Keys.Auth = b64.EncodeToString(key.PublicKey().Bytes()), b64.EncodeToString(p.auth)
	return p
}

// read decrypts a message as RFC 8291 describes.
func (p phone) read(t *testing.T, body []byte) (m map[string]any) {
	t.Helper()
	salt, sender, sealed := body[:16], body[21:21+int(body[20])], body[21+int(body[20]):]
	pub, err := ecdh.P256().NewPublicKey(sender)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := p.key.ECDH(pub)
	if err != nil {
		t.Fatal(err)
	}
	derive := func(secret, salt []byte, info string, n int) []byte {
		out, err := hkdf.Key(sha256.New, secret, salt, info, n)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	ikm := derive(shared, p.auth, "WebPush: info\x00"+string(p.key.PublicKey().Bytes())+string(sender), 32)
	block, _ := aes.NewCipher(derive(ikm, salt, "Content-Encoding: aes128gcm\x00", 16))
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, derive(ikm, salt, "Content-Encoding: nonce\x00", 12), sealed, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(plain[:bytes.LastIndexByte(plain, 2)], &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// signed checks the signature and claims a push service requires.
func signed(t *testing.T, r *http.Request, public string) {
	t.Helper()
	token, key, ok := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "vapid t="), ", k=")
	parts := strings.Split(token, ".")
	if !ok || key != public || len(parts) != 3 {
		t.Fatal(r.Header)
	}
	raw, _ := b64.DecodeString(key)
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	sig, _ := b64.DecodeString(parts[2])
	if len(sig) != 64 || !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("bad signature")
	}
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	raw, _ = b64.DecodeString(parts[1])
	if err := json.Unmarshal(raw, &claims); err != nil || claims.Aud != "https://"+r.URL.Host || !strings.HasPrefix(claims.Sub, "mailto:") || time.Until(time.Unix(claims.Exp, 0)) > 24*time.Hour {
		t.Fatal(claims, err)
	}
}

func TestPushReachesTheDevice(t *testing.T) {
	dir := t.TempDir()
	cfg := config.NotifySettings{IncludeDetails: true}
	s, err := New(dir, func() config.NotifySettings { return cfg })
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Test(t.Context()); !errors.Is(err, ErrNoDevices) {
		t.Fatal(err)
	}
	mine, old := newPhone(t, "https://web.push.example/abc"), newPhone(t, "https://web.push.example/gone")
	for _, d := range []struct {
		p    phone
		name string
	}{{mine, " My\n iPhone "}, {old, ""}, {mine, "iPhone"}} {
		if _, err := s.Add(d.p.sub, d.name); err != nil {
			t.Fatal(err)
		}
	}
	key := s.PublicKey()
	if s, err = New(dir, func() config.NotifySettings { return cfg }); err != nil || s.PublicKey() != key {
		t.Fatal("lost the keys", err)
	}
	if list := s.Devices(); len(list) != 2 || list[0].Name != "iPhone" || list[1].Name != "Browser" {
		t.Fatal(list)
	}
	if info, err := os.Stat(filepath.Join(dir, "push.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("others can read push.json", err)
	}
	var mu sync.Mutex
	var got []map[string]any
	var urgency string
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "gone") {
			return &http.Response{StatusCode: http.StatusGone, Body: http.NoBody}, nil
		}
		body, _ := io.ReadAll(r.Body)
		signed(t, r, key)
		got, urgency = append(got, mine.read(t, body)), r.Header.Get("Urgency")
		return &http.Response{StatusCode: http.StatusCreated, Body: http.NoBody}, nil
	})
	long := strings.Repeat("é", 5000)
	if sent, err := s.Send(t.Context(), Message{Title: "Flights", Body: "**Lisbon** " + long, Path: "/?chat=main"}); !sent || err == nil {
		t.Fatal("should mention the removed device", sent, err)
	}
	if len(s.Devices()) != 1 || len(got) != 1 || got[0]["title"] != "Flights" || !strings.HasPrefix(got[0]["body"].(string), "Lisbon é") || got[0]["path"] != "/?chat=main" || urgency != "normal" {
		t.Fatal(got, urgency, s.Devices())
	}
	// Quiet hours hold back what is not urgent, and details can be left out.
	cfg = config.NotifySettings{QuietStart: "22:00", QuietEnd: "07:00"}
	s.now = func() time.Time { return time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC) }
	s.loc = time.UTC
	if sent, err := s.Send(t.Context(), Message{Title: "later"}); sent || err != nil {
		t.Fatal(sent, err)
	}
	if sent, err := s.Send(t.Context(), Message{Title: "now", Body: "private", Urgent: true}); !sent || err != nil || got[1]["body"] != "" || urgency != "high" {
		t.Fatal(sent, err, got)
	}
	s.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 403, Status: "403 Forbidden", Body: io.NopCloser(strings.NewReader("BadJwtToken"))}, nil
	})
	if err := s.Test(t.Context()); err == nil || !strings.Contains(err.Error(), "BadJwtToken") || len(s.Devices()) != 1 {
		t.Fatal(err)
	}
	if err := s.Remove(s.Devices()[0].ID); err != nil || len(s.Devices()) != 0 {
		t.Fatal(err)
	}
}

func TestOnlyPublicPushServices(t *testing.T) {
	s, err := New(t.TempDir(), func() config.NotifySettings { return config.NotifySettings{} })
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "http://push.example/a", "https://user@push.example/a", "file:///etc/passwd"} {
		if _, err := s.Add(newPhone(t, bad).sub, "x"); err == nil {
			t.Error("accepted", bad)
		}
	}
	if _, err := s.Add(newPhone(t, "https://127.0.0.1:1/a").sub, "x"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := s.Test(ctx); !errors.Is(err, netguard.ErrBlocked) {
		t.Fatal(err)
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
