// Package phone helps the user open Breeze on a phone. It finds the address
// Tailscale gives this computer and issues short codes that sign a phone in.
package phone

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"math/big"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Setup is what remains before a phone can reach this computer.
type Setup string

const (
	Install Setup = "install" // Tailscale is missing.
	SignIn  Setup = "signin"  // Tailscale is installed but not connected.
	Serve   Setup = "serve"   // Tailscale does not pass requests to Breeze.
	Ready   Setup = "ready"
)

// Run executes a Tailscale command. Tests replace it.
type Run func(ctx context.Context, args ...string) ([]byte, error)

func tailscale(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "tailscale", args...).Output()
}

// Tailscale reports how far setup is and, once ready, the HTTPS address that
// reaches the given local port. It only reads Tailscale's status.
func Tailscale(ctx context.Context, port string, run Run) (Setup, string) {
	if run == nil {
		run = tailscale
	}
	raw, err := run(ctx, "status", "--json")
	if errors.Is(err, exec.ErrNotFound) {
		return Install, ""
	}
	var status struct {
		BackendState string
		Self         struct{ DNSName string }
	}
	if json.Unmarshal(raw, &status) != nil || status.BackendState != "Running" {
		return SignIn, ""
	}
	raw, err = run(ctx, "serve", "status", "--json")
	var serve struct {
		Web map[string]struct {
			Handlers map[string]struct{ Proxy string }
		}
	}
	if err != nil || json.Unmarshal(raw, &serve) != nil {
		return Serve, ""
	}
	host := strings.TrimSuffix(status.Self.DNSName, ".")
	for at, web := range serve.Web {
		name, https, _ := strings.Cut(at, ":")
		target, err := url.Parse(web.Handlers["/"].Proxy)
		if err != nil || !strings.EqualFold(name, host) || target.Port() != port {
			continue
		}
		if https == "443" {
			return Ready, "https://" + host
		}
		if https != "80" {
			return Ready, "https://" + host + ":" + https
		}
	}
	return Serve, ""
}

const (
	// Letters and digits that are hard to confuse when copied by hand.
	alphabet   = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	codeLength = 8
	codeLife   = 10 * time.Minute
	maxWrong   = 10
)

// Codes holds the one sign-in code that is valid at a time.
type Codes struct {
	mu      sync.Mutex
	code    string
	expires time.Time
	wrong   int
	used    bool
	now     func() time.Time
}

func (c *Codes) time() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// New replaces any earlier code.
func (c *Codes) New() (string, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := make([]byte, codeLength)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		b[i] = alphabet[n.Int64()]
	}
	c.code, c.expires, c.wrong, c.used = string(b), c.time().Add(codeLife), 0, false
	return c.code[:4] + "-" + c.code[4:], c.expires
}

// Redeem accepts the current code once. Too many wrong guesses cancel it.
func (c *Codes) Redeem(code string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.code == "" || c.time().After(c.expires) {
		return false
	}
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
	if code != c.code {
		if c.wrong++; c.wrong >= maxWrong {
			c.code = ""
		}
		return false
	}
	c.code, c.used = "", true
	return true
}

// Used reports whether the latest code signed a device in.
func (c *Codes) Used() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.used
}
