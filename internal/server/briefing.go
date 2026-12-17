package server

import (
	"github.com/lukemuz/breeze/internal/briefing"
	"net/http"
	"time"
)

func (s *Server) briefing(now time.Time) briefing.Report {
	e := s.engine
	problems := e.Goals.Issues()
	notes, err := e.Notebook.List()
	if err != nil {
		problems["notebook"] = "Cannot check deadlines. " + err.Error()
	}
	extra, err := s.engine.Agenda.Brief(now)
	if err != nil {
		problems["accounts"] = err.Error()
	}
	return e.Briefing.Build(now, notes, e.Goals.List(), e.Inbox.Active(), e.Approvals.ListPending(), problems, extra)
}
func (s *Server) handleBriefing(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, s.briefing(time.Now()))
}
func (s *Server) handleBriefingReview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
	}
	if decodeJSON(r, &req) != nil {
		writeError(w, 400, "review action required")
		return
	}
	now := time.Now()
	for _, it := range s.briefing(now).Items {
		if it.ID != r.PathValue("item") {
			continue
		}
		if it.Kind == "decision" || it.Kind == "warning" {
			writeError(w, 409, "resolve this item directly")
			return
		}
		if err := s.engine.Briefing.Set(it.ID, req.Action, now); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		s.engine.GoalChanged("")
		writeOK(w, 200, nil)
		return
	}
	writeError(w, 409, "this item has changed")
}
