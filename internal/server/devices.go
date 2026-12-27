package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/localfile"
)

type deviceKey struct{}
type signedDevice struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Added time.Time `json:"added"`
}
type credential struct {
	signedDevice
	Digest  [32]byte
	revoked chan struct{}
}

type devices struct {
	sync.Mutex
	path  string
	saved []credential
}

func (d *devices) load(dir string) error {
	d.path = filepath.Join(dir, "devices.json")
	if err := localfile.Read(d.path, &d.saved); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for i := range d.saved {
		d.saved[i].revoked = make(chan struct{})
	}
	return nil
}

func (d *devices) issue(name string) (string, error) {
	d.Lock()
	defer d.Unlock()
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || len(name) > 80 {
		name = "Phone"
	}
	token := rand.Text() + rand.Text()
	next := append(d.saved, credential{signedDevice{rand.Text(), name, time.Now().UTC()}, sha256.Sum256([]byte(token)), make(chan struct{})})
	if err := localfile.Save(d.path, next); err != nil {
		return "", err
	}
	d.saved = next
	return token, nil
}

func (d *devices) authenticate(token string) (credential, bool) {
	d.Lock()
	defer d.Unlock()
	digest := sha256.Sum256([]byte(token))
	for _, c := range d.saved {
		if c.Digest == digest {
			return c, true
		}
	}
	return credential{}, false
}
func (d *devices) list() []signedDevice {
	d.Lock()
	defer d.Unlock()
	out := []signedDevice{}
	for _, c := range d.saved {
		out = append(out, c.signedDevice)
	}
	return out
}

func device(r *http.Request) credential {
	c, _ := r.Context().Value(deviceKey{}).(credential)
	return c
}

// Authorize the route selected by ServeMux, including escaped path segments.
// New administrative routes are desktop-only unless explicitly added here.
func (s *Server) authorizePhone(w http.ResponseWriter, r *http.Request, token string) *http.Request {
	c, ok := s.devices.authenticate(token)
	if !ok {
		writeError(w, 401, "This device is signed out.")
		return nil
	}
	_, pattern := s.mux.Handler(r)
	_, path, _ := strings.Cut(pattern, " ")
	switch strings.SplitN(strings.TrimPrefix(path, "/api/"), "/", 2)[0] {
	case "state", "events", "chat", "models", "voice", "approvals", "inbox", "briefing", "notes", "artifacts", "push", "projects", "folder", "changes":
	case "phone":
		if pattern != "GET /api/phone" && pattern != "DELETE /api/phone/devices/{id}" {
			writeError(w, 403, "Use the desktop to connect a phone.")
			return nil
		}
	default:
		writeError(w, 403, "This action is available on the desktop.")
		return nil
	}
	return r.WithContext(context.WithValue(r.Context(), deviceKey{}, c))
}

func (s *Server) handleRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if c := device(r); c.ID != "" {
		if id != "self" {
			writeError(w, 403, "Use the desktop to manage devices.")
			return
		}
		id = c.ID
	}
	d := &s.devices
	d.Lock()
	defer d.Unlock()
	i := slices.IndexFunc(d.saved, func(c credential) bool { return c.ID == id })
	if i < 0 {
		writeError(w, 404, "This device is already signed out.")
		return
	}
	next := slices.Delete(slices.Clone(d.saved), i, i+1)
	if err := s.engine.Notify.RemoveOwner(id); err != nil {
		writeError(w, 500, "Could not disconnect notifications.")
		return
	}
	if err := localfile.Save(d.path, next); err != nil {
		writeError(w, 500, "Could not sign out device.")
		return
	}
	close(d.saved[i].revoked)
	d.saved = next
	writeOK(w, 200, nil)
}
