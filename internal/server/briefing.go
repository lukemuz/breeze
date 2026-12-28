package server

import (
	"net/http"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/engine"
)

func (s *Server) briefing(now time.Time) briefing.Report {
	return s.engine.BriefingReport(now)
}
func (s *Server) handleBriefing(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rep := s.briefing(time.Now())
	writeJSON(w, 200, struct {
		briefing.Report
		Summary engine.Summary `json:"summary"`
	}{rep, s.engine.SummaryFor(rep)})
}

func (s *Server) handleBriefingSummary(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		Refresh bool `json:"refresh"`
	}
	if decodeJSON(r, &req) != nil {
		writeError(w, 400, "invalid summary request")
		return
	}
	s.engine.GenerateSummary(r.Context(), req.Refresh)
	writeOK(w, 200, nil)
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
		if req.Action == "review" && it.Chat != "" && (it.Kind == "update" || it.Kind == "failure") {
			_ = s.engine.MarkRead(r.Context(), it.Chat)
		}
		s.engine.Changed()
		writeOK(w, 200, nil)
		return
	}
	writeError(w, 409, "this item has changed")
}
