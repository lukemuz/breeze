package server

import (
	"net/http"

	"github.com/lukemuz/breeze/internal/desktop"
)

func (s *Server) handleLaunch(w http.ResponseWriter, r *http.Request) {
	var input struct{ Ticket string }
	w.Header().Set("Cache-Control", "no-store")
	if !s.desktop.Local(r) || decodeJSON(r, &input) != nil || !s.desktop.Redeem(input.Ticket) {
		writeError(w, 403, "This shortcut expired. Open the Breeze app again.")
		return
	}
	writeJSON(w, 200, map[string]string{"token": s.token})
}

func (s *Server) handleQuit(w http.ResponseWriter, r *http.Request) {
	if !s.desktop.Local(r) || device(r).ID != "" {
		writeError(w, 403, "Quit Breeze on this computer.")
		return
	}
	writeOK(w, 200, nil)
	s.desktop.Stop()
}

func (s *Server) handleReveal(w http.ResponseWriter, r *http.Request) {
	if !s.desktop.Local(r) || device(r).ID != "" {
		writeError(w, 403, "Open folders on this computer.")
		return
	}
	var input struct {
		Folder string
		Linked bool
	}
	if decodeJSON(r, &input) != nil {
		writeError(w, 400, "Choose a folder.")
		return
	}
	path, err := s.engine.FolderPath(input.Folder, input.Linked)
	if err != nil || desktop.OpenDirectory(path) != nil {
		writeError(w, 400, "Could not open this folder. Check that it still exists and your file manager is available.")
		return
	}
	writeOK(w, 200, nil)
}
