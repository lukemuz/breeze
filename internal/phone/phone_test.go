package phone

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestTailscaleSetup(t *testing.T) {
	const up = `{"BackendState":"Running","Self":{"DNSName":"desk.tail1.ts.net."}}`
	web := func(at, proxy string) string {
		return `{"TCP":{"443":{"HTTPS":true}},"Web":{"` + at + `":{"Handlers":{"/":{"Proxy":"` + proxy + `"}}}}}`
	}
	for _, c := range []struct {
		name, status, serve string
		err                 error
		setup               Setup
		address             string
	}{
		{"missing", "", "", &exec.Error{Name: "tailscale", Err: exec.ErrNotFound}, Install, ""},
		{"signed out", `{"BackendState":"NeedsLogin"}`, "", nil, SignIn, ""},
		{"stopped", "", "", errors.New("exit 1"), SignIn, ""},
		{"not serving", up, `{}`, nil, Serve, ""},
		{"another app", up, web("desk.tail1.ts.net:443", "http://127.0.0.1:3000"), nil, Serve, ""},
		{"plain http", up, web("desk.tail1.ts.net:80", "http://127.0.0.1:8787"), nil, Serve, ""},
		{"ready", up, web("desk.tail1.ts.net:443", "http://127.0.0.1:8787"), nil, Ready, "https://desk.tail1.ts.net"},
		{"other port", up, web("desk.tail1.ts.net:8443", "http://localhost:8787"), nil, Ready, "https://desk.tail1.ts.net:8443"},
	} {
		setup, address := Tailscale(t.Context(), "8787", func(_ context.Context, args ...string) ([]byte, error) {
			if args[0] == "serve" {
				return []byte(c.serve), nil
			}
			return []byte(c.status), c.err
		})
		if setup != c.setup || address != c.address {
			t.Errorf("%s: %s %q", c.name, setup, address)
		}
	}
}

func TestCodes(t *testing.T) {
	now := time.Now()
	c := Codes{now: func() time.Time { return now }}
	if c.Redeem("") {
		t.Fatal("no code yet")
	}
	code, _ := c.New()
	if c.Used() || !c.Redeem(" "+strings.ToLower(code)) || !c.Used() || c.Redeem(code) {
		t.Fatal("a code works once")
	}
	code, expires := c.New()
	now = expires.Add(time.Second)
	if c.Redeem(code) {
		t.Fatal("expired")
	}
	code, _ = c.New()
	for range maxWrong {
		c.Redeem("wrong")
	}
	if c.Redeem(code) || c.Used() {
		t.Fatal("guessing should cancel the code")
	}
}
