package server

import "net/http"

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
