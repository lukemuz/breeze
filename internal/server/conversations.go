package server

import (
	"errors"
	"net/http"

	"github.com/lukemuz/breeze/internal/engine"
)

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var q engine.ConversationQuery
	if err := decodeJSON(r, &q); err != nil {
		writeError(w, 400, "invalid query")
		return
	}
	page, err := s.engine.SearchConversations(r.Context(), q, 20)
	if errors.Is(err, engine.ErrQuery) {
		writeError(w, 400, err.Error())
		return
	}
	chatResponse(w, page, err)
}

func (s *Server) handleConversation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	view, err := s.engine.Conversation(r.Context(), r.PathValue("ref"))
	chatResponse(w, view, err)
}

func (s *Server) handleSuggestion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Session string `json:"session"`
		Save    *bool  `json:"save"`
		Text    string `json:"text"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Save == nil {
		writeError(w, 400, "choose save or dismiss")
		return
	}
	err := s.engine.ResolveSuggestion(r.Context(), req.Session, r.PathValue("id"), req.Text, *req.Save)
	if err != nil {
		noteError(w, err)
		return
	}
	writeOK(w, 200, nil)
}
