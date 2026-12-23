package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/lukemuz/breeze/internal/engine"
)

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	models, err := s.engine.Models(r.Context())
	out := map[string]any{"models": models}
	if err != nil {
		out["problem"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleChatModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		engine.ModelChoice
		SessionID string `json:"session_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	turnError(w, s.engine.SetChatModel(r.Context(), req.SessionID, req.ModelChoice), http.StatusOK)
}

func (s *Server) handleChatRetry(w http.ResponseWriter, r *http.Request) {
	var req struct {
		engine.ModelChoice
		SessionID string   `json:"session_id"`
		MCP       []string `json:"mcp"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	turnError(w, s.engine.StartChatRequest(context.Background(), engine.ChatRequest{
		SessionID: req.SessionID, Tools: req.MCP, Retry: true, Model: req.ModelChoice,
	}), http.StatusAccepted)
}

func turnError(w http.ResponseWriter, err error, ok int) {
	switch {
	case err == nil:
		writeOK(w, ok, nil)
	case errors.Is(err, engine.ErrBusy):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, engine.ErrSession):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}
