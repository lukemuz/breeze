package server

import (
	"github.com/lukemuz/breeze/internal/agenda"
	"net/http"
	"time"
)

func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "GET" {
		key, id := r.URL.Query().Get("account"), r.URL.Query().Get("message")
		if key == "" && id != "" {
			writeError(w, 400, "select an account")
			return
		}
		views, err := s.engine.Agenda.Views(time.Now(), key, id)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, views)
		return
	}
	var cmd agenda.Command
	if err := decodeJSON(r, &cmd); err != nil {
		writeError(w, 400, "invalid account command")
		return
	}
	result, err := s.engine.Agenda.Apply(cmd, time.Now())
	if err != nil {
		writeError(w, 409, err.Error())
		return
	}
	s.engine.GoalChanged("")
	writeOK(w, 200, map[string]any{"draft": result})
}
