package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/lukemuz/breeze/internal/notify"
	"github.com/lukemuz/breeze/internal/phone"
)

// address finds the HTTPS address that works on the user's phone. One set in
// Settings wins over Tailscale's.
func (s *Server) address(ctx context.Context) (phone.Setup, string) {
	if u := s.engine.Settings.Get().Notify.AppURL; strings.HasPrefix(u, "https://") {
		return phone.Ready, u
	}
	return phone.Tailscale(ctx, s.port, s.tailscale)
}

func (s *Server) handlePhone(w http.ResponseWriter, r *http.Request) {
	if c := device(r); c.ID != "" {
		var list = []notify.Device{}
		for _, d := range s.engine.Notify.Devices() {
			if d.Owner == c.ID {
				list = append(list, d)
			}
		}
		writeJSON(w, 200, map[string]any{"devices": list, "push_key": s.engine.Notify.PublicKey()})
		return
	}
	setup, address := s.address(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"setup": setup, "address": address, "port": s.port,
		"signed_in": s.codes.Used(), "sessions": s.devices.list(),
		"push_key": s.engine.Notify.PublicKey(), "devices": s.engine.Notify.Devices(),
	})
}

// handlePhoneCode starts signing a phone in. The code works once.
func (s *Server) handlePhoneCode(w http.ResponseWriter, r *http.Request) {
	setup, address := s.address(r.Context())
	if setup != phone.Ready {
		writeError(w, http.StatusConflict, "finish setting up Tailscale first")
		return
	}
	code, expires := s.codes.New()
	// The code follows # so that it never reaches a server log.
	link := address + "/#phone=" + code
	image, err := qrImage(link)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "expires": expires.UTC().Format(time.RFC3339), "link": link, "qr": image})
}

// handlePair needs no token. It trades a code for one.
func (s *Server) handlePair(w http.ResponseWriter, r *http.Request) {
	var req struct{ Code, Name string }
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.codes.Redeem(req.Code) {
		writeError(w, http.StatusForbidden, "That code doesn't work or has expired. Get a new one on your computer.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	token, err := s.devices.issue(req.Name)
	if err != nil {
		writeError(w, 500, "Could not pair this device.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	owner := device(r).ID
	if owner != "" {
		s.devices.Lock()
		defer s.devices.Unlock()
		select {
		case <-device(r).revoked:
			writeError(w, 401, "Signed out")
			return
		default:
		}
	}
	if id := r.PathValue("id"); id != "" {
		for _, d := range s.engine.Notify.Devices() {
			if id == d.ID && owner != "" && owner != d.Owner {
				writeError(w, 403, "Choose this device.")
				return
			}
		}
		if err := s.engine.Notify.Remove(id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeOK(w, http.StatusOK, nil)
		return
	}
	var req struct {
		Name         string
		Subscription notify.Subscription
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, err := s.engine.Notify.AddFor(req.Subscription, req.Name, owner)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleNotifyTest(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.engine.Notify.Test(ctx); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, notify.ErrNoDevices) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	writeOK(w, http.StatusOK, nil)
}

// qrImage draws text as an SVG with the margin scanners expect.
func qrImage(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const margin = 4
	size := code.Size + 2*margin
	var path strings.Builder
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", x+margin, y+margin)
			}
		}
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><path fill="#fff" d="M0 0h%dv%dH0z"/><path d="%s"/></svg>`, size, size, size, size, path.String()), nil
}
