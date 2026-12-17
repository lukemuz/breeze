package server

import (
	"errors"
	"net/http"

	"github.com/lukemuz/breeze/internal/projects"
)

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var p projects.Project
		if decodeJSON(r, &p) != nil {
			writeError(w, 400, "invalid project")
			return
		}
		p, err := s.engine.Projects.Save(p)
		if err != nil {
			status := 500
			if errors.Is(err, projects.ErrInvalid) {
				status = 400
			}
			if errors.Is(err, projects.ErrConflict) {
				status = 409
			}
			writeError(w, status, err.Error())
			return
		}
		writeJSON(w, 200, p)
		return
	}
	list, err := s.engine.ProjectList()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, list)
}
