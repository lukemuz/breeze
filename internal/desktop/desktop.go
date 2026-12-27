// Package desktop connects the installed launcher to one loopback host.
// The browser receives a short-lived, single-use ticket in a fragment.
// The persistent API token never appears in process arguments or logs.
package desktop

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/localfile"
)

type instance struct {
	Address string
	Key     string
	Proof   string
}

type Host struct {
	instance
	Stop    func()
	mu      sync.Mutex
	tickets map[string]time.Time
}

func New(dir, addr string, stop func()) (*Host, error) {
	h := &Host{instance: instance{addr, rand.Text(), rand.Text()}, Stop: stop, tickets: map[string]time.Time{}}
	return h, localfile.Save(filepath.Join(dir, "desktop.json"), h.instance)
}

func (h *Host) Ticket() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	for key, until := range h.tickets {
		if !now.Before(until) {
			delete(h.tickets, key)
		}
	}
	key := rand.Text() + rand.Text()
	h.tickets[key] = now.Add(time.Minute)
	return key
}

func (h *Host) Redeem(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	until := h.tickets[key]
	delete(h.tickets, key)
	return time.Now().Before(until)
}

// Require the direct loopback address and reject foreign browser origins
// even if a proxy maps a public host to this port.
func (h *Host) Local(r *http.Request) bool {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && ip == "127.0.0.1" && r.Host == h.Address && r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("Forwarded") == "" &&
		(r.Header.Get("Origin") == "" || r.Header.Get("Origin") == "http://"+h.Address)
}

// Direct reports that a request comes from a browser on this computer, and not
// through a proxy or from a page on another site.
func Direct(r *http.Request) bool {
	host := func(address string) string {
		if h, _, err := net.SplitHostPort(address); err == nil {
			return h
		}
		return address
	}
	own := host(r.Host)
	origin := r.Header.Get("Origin")
	return net.ParseIP(host(r.RemoteAddr)).IsLoopback() && (own == "localhost" || net.ParseIP(own).IsLoopback()) &&
		r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("Forwarded") == "" && (origin == "" || origin == "http://"+r.Host)
}

type activation struct{ Proof, Ticket string }

// Reopening the app should never start another scheduler. Only a second
// launcher with access to the private data directory can request a ticket.
func (h *Host) Activate(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Breeze-Launcher")
	if !h.Local(r) || subtle.ConstantTimeCompare([]byte(key), []byte(h.Key)) != 1 {
		http.Error(w, "Open Breeze on this computer.", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(activation{h.Proof, h.Ticket()})
}

func Reopen(dir, addr string) (string, error) {
	problem := errors.New("Breeze could not use its local address. Close any other copy or service on " + addr + " and try again.")
	var prev instance
	if localfile.Read(filepath.Join(dir, "desktop.json"), &prev) != nil || prev.Address != addr || prev.Key == "" || prev.Proof == "" {
		return "", problem
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest("POST", "http://"+addr+"/api/desktop/open", nil)
	if err != nil {
		return "", problem
	}
	req.Header.Set("Breeze-Launcher", prev.Key)
	res, err := client.Do(req)
	if err != nil {
		return "", problem
	}
	defer res.Body.Close()
	var a activation
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&a) != nil || a.Proof != prev.Proof || a.Ticket == "" {
		return "", problem
	}
	return a.Ticket, nil
}

// OpenDirectory only passes absolute, existing directories to the OS launcher.
func OpenDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !filepath.IsAbs(path) || !info.IsDir() {
		return errors.New("folder unavailable")
	}
	return openTarget(path)
}
