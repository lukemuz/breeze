package server

import (
	"errors"
	"net/http"

	"github.com/lukemuz/breeze/internal/notebook"
)

func noteError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, notebook.ErrMissing) {
		status = http.StatusNotFound
	}
	if errors.Is(err, notebook.ErrConflict) {
		status = http.StatusConflict
	}
	writeError(w, status, err.Error())
}
func (s *Server) handleNotes(w http.ResponseWriter, r *http.Request) {
	notes, err := s.engine.Notebook.List()
	if err != nil {
		noteError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, notes)
}
func (s *Server) saved(w http.ResponseWriter, n notebook.Note, err error) {
	if err != nil {
		noteError(w, err)
		return
	}
	s.engine.NotesChanged()
	writeJSON(w, http.StatusOK, n)
}
func (s *Server) handleSaveNote(w http.ResponseWriter, r *http.Request) {
	var req notebook.Note
	if err := decodeJSON(r, &req); err != nil {
		noteError(w, err)
		return
	}
	req.Editor = ""
	n, err := s.engine.Notebook.Save(req)
	s.saved(w, n, err)
}
func (s *Server) handleNoteHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if v := r.PathValue("version"); v != "" {
		n, err := s.engine.Notebook.Version(id, v)
		if err != nil {
			noteError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, n)
		return
	}
	versions, err := s.engine.Notebook.History(id)
	if err != nil {
		noteError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, versions)
}
func (s *Server) handleTask(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Revision string `json:"revision"`
		Line     *int   `json:"line"`
		Done     *bool  `json:"done"`
	}
	if err := decodeJSON(r, &req); err != nil {
		noteError(w, err)
		return
	}
	if req.Line == nil || req.Done == nil || req.Revision == "" {
		writeError(w, 400, "task line, state and note revision are required")
		return
	}
	n, err := s.engine.Notebook.Toggle(r.PathValue("id"), req.Revision, *req.Line, *req.Done)
	s.saved(w, n, err)
}
