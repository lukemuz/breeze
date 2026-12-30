package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/memory"
)

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	var models []engine.ModelOption
	var err error
	if agent := r.URL.Query().Get("agent"); agent != "" {
		models, err = s.engine.AgentModels(r.Context(), config.ProviderKind(agent))
	} else {
		models, err = s.engine.Models(r.Context())
	}
	out := map[string]any{"models": models}
	if err != nil {
		out["problem"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleHideModels(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider config.ProviderKind `json:"provider"`
		Hidden   bool                `json:"hidden"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	turnError(w, s.engine.HideModels(req.Provider, req.Hidden), http.StatusOK)
}

func (s *Server) handleChatCommands(w http.ResponseWriter, r *http.Request) {
	session := r.URL.Query().Get("session")
	list, err := s.engine.AgentCommands(r.Context(), session)
	if err != nil {
		turnError(w, err, http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commands": list, "efforts": s.engine.ChatEfforts(r.Context(), session)})
}

func (s *Server) handleChatEffort(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		Effort    string `json:"effort"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	turnError(w, s.engine.SetChatEffort(r.Context(), req.SessionID, req.Effort), http.StatusOK)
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
		Work      *engine.Work
		Artifact  string `json:"artifact"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	turnError(w, s.engine.StartChatRequest(context.Background(), engine.ChatRequest{
		SessionID: req.SessionID, Tools: req.MCP, Retry: true, Model: req.ModelChoice, Artifact: req.Artifact, Work: req.Work,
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

func (s *Server) handleChatEdit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string   `json:"session_id"`
		MessageID string   `json:"message_id"`
		Text      string   `json:"text"`
		MCP       []string `json:"mcp"`
		Work      *engine.Work
		Artifact  string `json:"artifact"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.MessageID == "" {
		writeError(w, http.StatusBadRequest, "choose a message to edit")
		return
	}
	turnError(w, s.engine.StartChatRequest(context.Background(), engine.ChatRequest{
		SessionID: req.SessionID, Tools: req.MCP, Edit: req.MessageID, Text: req.Text, Artifact: req.Artifact, Work: req.Work,
	}), http.StatusAccepted)
}

func (s *Server) handleChatNotes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string   `json:"session_id"`
		NoteIDs   []string `json:"note_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	turnError(w, s.engine.SetChatNotes(r.Context(), req.SessionID, req.NoteIDs), http.StatusOK)
}

func (s *Server) handleMemoryUndo(w http.ResponseWriter, r *http.Request) {
	err := s.engine.UndoMemory(r.PathValue("id"))
	if errors.Is(err, memory.ErrUndo) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	turnError(w, err, http.StatusOK)
}
